(() => {
  "use strict";
  const uiText = globalThis.BngLocale?.text || (value => value);

  const byId = (id) => document.getElementById(id);
  const view = window.BngClientView;
  const ui = {
    authBadge: byId("auth-badge"), playerInline: byId("player-inline"), portalInline: byId("portal-inline"),
    loading: byId("loading"), loadingText: byId("loading-text"), error: byId("error"), errorText: byId("error-text"),
    loginPanel: byId("login-panel"), loginForm: byId("login-form"), loginButton: byId("login-button"),
    accessCode: byId("access-code"), restoreButton: byId("restore-button"), sessionPanel: byId("session-panel"),
    playerName: byId("player-name"), restoreNote: byId("restore-note"), portalAddress: byId("portal-address"),
    protection: byId("protection"), logoutButton: byId("logout-button"), refreshButton: byId("refresh-button"),
    createPanel: byId("create-panel"), createForm: byId("create-form"), createOpponent: byId("create-opponent"),
    createMode: byId("create-mode"), createFormat: byId("create-format"),
    createServer: byId("create-server"), createRoom: byId("create-room"),
    createButton: byId("create-button"), opponents: byId("opponent-options"), seekPanel: byId("seek-panel"),
    seekForm: byId("seek-form"), seekMode: byId("seek-mode"), seekServer: byId("seek-server"), seekRoom: byId("seek-room"),
    seekButton: byId("seek-button"), stopSeekButton: byId("stop-seek-button"), ownSeekBadge: byId("own-seek-badge"),
    ownSeekSummary: byId("own-seek-summary"), publicPanel: byId("public-panel"), hostsPanel: byId("hosts-panel"),
    signedOut: byId("matches-signed-out"), empty: byId("matches-empty"), unavailable: byId("matches-unavailable"),
    list: byId("match-list"), seekingEmpty: byId("seeking-empty"), seekingList: byId("seeking-list"),
    hostsEmpty: byId("hosts-empty"), hostList: byId("host-list"), announcer: byId("announcer"),
    runtimeConfigPanel: byId("runtime-config-panel"), runtimeConfigForm: byId("runtime-config-form"),
    gameFolder: byId("game-folder"), detectFolderButton: byId("detect-folder-button"),
    observationPanel: byId("observation-panel"),
    observationGame: byId("observation-game"), observationState: byId("observation-state"),
    observationStatus: byId("observation-status"), observationResult: byId("observation-result"),
    observationReport: byId("observation-report"), observationError: byId("observation-error"),
    observationTimeline: byId("observation-timeline"), cancelObservationButton: byId("cancel-observation-button")
  };

  let current = {
    revision: 0,
    auth: { signedIn: false, restored: false, player: "", portal: "", protection: "" },
    matches: [], opponents: [], ownSeek: null, seeking: [], hosts: [],
    config: { available: false, gameFolder: "" }, observation: null, reports: [],
    busy: true, status: uiText("Desktop-Verbindung wird vorbereitet …"), error: ""
  };
  let announcedStatus = "";
  let invoking = false;
  let network, community, libraryFolder, pendingInvite, activePage = "network";
  let creating = false, invitationPress, lostInvitations = new Map();
  let navigation = 0;
  const bridgeCall = (method,...args) => window.go.main.Bridge[method](...args);
  let homeTimer, polling = false, pollAfter = 0;
  let dismissedIssue = "";
  function sessionNotice() {
    const { sessionIssue: issue, signedIn } = current.auth;
    const expired = issue === "expired" && !signedIn;
    const verify = signedIn && (issue === "check" || issue === "unverified");
    const notice = byId("session-notice");
    notice.hidden = (!expired && !verify) || dismissedIssue === issue || activePage === "account";
    if (notice.hidden) return;
    byId("session-title").textContent = expired ? uiText("Portal-Anmeldung abgelehnt") :
      issue === "check" ? uiText("Bitte prüfe deine Portal-Anmeldung.") : uiText("Deine Portal-Anmeldung ist noch nicht bestätigt.");
    byId("session-detail").textContent = expired ?
      uiText("Melde dich erneut an. Falls dein Konto nicht mehr besteht, registriere dich neu.") : uiText("Die gespeicherte Anmeldung bleibt bis zur Prüfung erhalten.");
    byId("session-action").textContent = expired ? uiText("Erneut anmelden") : uiText("Anmeldung prüfen");
    byId("session-register").hidden = !expired;
    byId("session-register").disabled = byId("session-action").disabled = !!current.busy;
  }
  function waitingForPortal() {
    return !document.hidden && current.auth?.signedIn && current.auth.sessionIssue !== "check" &&
      !current.busy && !current.observation?.active &&
      (activePage === "matches" || (activePage === "network" &&
        (current.ownSeek || current.matches?.some(m => ["reserved", "paired", "reported"].includes(m.state)))));
  }
  function scheduleHome() {
    clearTimeout(homeTimer);
    if (polling || !waitingForPortal() || !window.go?.main?.Bridge?.PollHome) return;
    const wait = Math.min(2147483647, Math.max(20000, pollAfter - Date.now()));
    homeTimer = setTimeout(async () => {
      if (!waitingForPortal()) return;
      if (invoking || Date.now() < pollAfter) return scheduleHome();
      polling = true;
      try {
        // Only changed lists are published through the regular client:snapshot gate.
        const delay = await bridgeCall("PollHome", current.revision);
        if (delay > 0) pollAfter = Date.now() + delay * 1000;
      } catch {
        // A background failure must not displace the current action or its error.
      } finally {
        polling = false;
        scheduleHome();
      }
    }, wait);
  }
  document.addEventListener("visibilitychange", scheduleHome);

  function show(page) {
    navigation++;
    closeSeek();
    byId("seek-updated").hidden = true;
    clearRematch();
    if (pendingInvite && page !== "account") forgetInvite();
    activePage = page;
    sessionNotice();
    for (const el of document.querySelectorAll("[data-page]")) el.hidden = el.dataset.page !== page;
    for (const el of document.querySelectorAll("[data-view]")) {
      if (el.dataset.view === page) el.setAttribute("aria-current","page");
      else el.removeAttribute("aria-current");
    }
    byId("portal-panels").hidden = !["account","settings","matches"].includes(page);
    if (page === "community" && !community && window.CommunityUI) {
      community = window.CommunityUI.mount(byId("community"), {invoke:communityCall,snapshot:()=>current,
        invite:(name,mode)=>invite(name,undefined,undefined,mode),openNetwork,showMatch,linkedRematch});
    }
    if (page === "library" && window.LibraryUI && libraryFolder !== (current.config?.gameFolder || "")) {
      libraryFolder = current.config?.gameFolder || "";
      window.LibraryUI.mount(byId("library"));
    }
    if (page === "settings") folders.update();
    if (page === "network") network?.seen();
    else network?.updateReturn();
    scheduleHome();
    window.scrollTo(0,0);
  }
  async function communityCall(method,...args) {
    const page = navigation;
    const reply = await bridgeCall(method,...args);
    // Apply Home replies through the same gate as events and the main view.
    if (method !== "Community" && (!stateGate.accept(reply) || page !== navigation))
      return {error:uiText("Die Ansicht hat sich geändert. Bitte aktualisieren.")};
    return reply;
  }
  function openNetwork(expected) {
    const match = current.matches?.find(m => m.id === expected.id);
    if (invoking || current.busy || !current.auth.signedIn || !view.canOpenNetwork(match, current.auth.player) ||
        ["game","mode","role","host","opponent","server","room"].some(k => match[k] !== expected[k]) ||
        !!match.appPaired !== !!expected.appPaired || !!match.tournament !== !!expected.tournament) return false;
    show("network");
    network.select(match);
    return true;
  }
  function forgetInvite() {
    pendingInvite = null;
    byId("pending-invite").hidden = true;
    byId("pending-invite-target").textContent = "";
  }
  function renderInvite() {
    if (!pendingInvite) return;
    const {name,server,room,portal,mode} = pendingInvite;
    if ((portal && portal !== current.auth.portal) || name.toLowerCase() === current.auth.player?.toLowerCase())
      return forgetInvite();
    byId("pending-invite").hidden = false;
    byId("pending-invite-target").textContent = (current.auth.signedIn ? uiText("Einladung an ") : uiText("Melde dich an für eine Einladung an ")) +
      [name,view.serverText(server),room,mode === "roper" ? "Roper" : ""].filter(Boolean).join(" · ");
    byId("prepare-invite").hidden = !current.auth.signedIn;
  }
  function invite(name,server,room,mode) {
    if (!name || name.toLowerCase() === current.auth.player?.toLowerCase()) return;
    if (!server) ({server,room} = network.invitationTarget());
    if (!current.auth.signedIn) {
      pendingInvite = {name,server,room,mode,portal:current.auth.portal};
      show("account");
      renderInvite();
      return;
    }
    show("matches");
    ui.createOpponent.value = name;
    ui.createServer.value = server;
    ui.createRoom.value = room;
    ui.createMode.value = mode === "roper" ? "roper" : "bng";
    ui.createFormat.value = "1";
    renderCreation();
    ui.createOpponent.focus();
  }

  // The controller owns the invitation check, including retries after a lost
  // portal response. A broken desktop bridge can also lose the entire reply.
  // In that case use only Refresh until the current account has been checked.
  // Changing the format must never bypass a pending invitation.
  const invitationKey = (name,mode,server,room) => JSON.stringify([name.toLowerCase(),mode,server,room]);
  function openInvitations(key) {
    return (current.matches || []).filter(m => m.id && m.game && m.host && !m.tournament && m.role === "guest" &&
      current.auth.player && m.opponent?.toLowerCase() === current.auth.player.toLowerCase() &&
      ["reserved","paired","reported"].includes(m.state) && invitationKey(m.host,m.mode,m.server,m.room) === key);
  }
  // Remember the first unique recovery even while a different form is visible.
  // A later cancellation must never redirect the user to another reservation.
  function trackLostInvitation(key, lost) {
    const candidates = openInvitations(key).filter(m => !lost.known.has(m.id));
    lost.open = candidates.length;
    // Home alone cannot distinguish a series from an unrelated single game.
    if (lost.bestOf === 3) return;
    if (!lost.id && candidates.length === 1) {
      lost.id = candidates[0].id;
      lost.game = candidates[0].game;
    }
    lost.match = candidates.find(m => m.id === lost.id && m.game === lost.game);
  }
  function creation() {
    const args = [ui.createOpponent.value.trim(), ui.createMode.value, ui.createServer.value, ui.createRoom.value.trim()];
    const key = invitationKey(...args);
    const entry = current.invitations?.find(m => invitationKey(m.opponent,m.mode,m.server,m.room) === key);
    const lost = lostInvitations.get(key);
    const bestOf = entry ? entry.bestOf ?? 1 : lost?.bestOf ?? Number(ui.createFormat.value);
    const action = {key,args,bestOf,locked:!!(entry || lost),type:"send",note:""};
    if (!entry && (!lost || lost.waiting)) return action;
    if (entry?.state === "pending" || entry?.state === "ambiguous") {
      action.type = "check";
    } else {
      const match = entry ? openInvitations(key).find(m => entry.state === "found" &&
        m.id === entry.matchId && (!entry.game || entry.game === m.game)) : lost.match;
      if (match) {
        action.type = "show";
        action.match = match;
        action.note = [uiText("Einladung gefunden"),match.game,uiText(match.stateText)].filter(Boolean).join(" · ");
        return action;
      }
      action.type = "refresh";
    }
    if (lost?.bestOf === 3 && lost.open)
      action.note = uiText("Das Format ist unbestätigt. Prüfe den Serienstand unter „Meine Begegnungen“. Es wird keine weitere Einladung gesendet.");
    else if (lost?.id) action.note = lost.open
      ? uiText("Die ursprüngliche Einladung ist nicht mehr offen. Eine andere Begegnung hat dieselben Angaben.")
      : uiText("Die ursprüngliche Einladung ist nicht mehr offen. Prüfen aktualisiert die Liste, ohne erneut einzuladen.");
    else action.note = entry?.state === "ambiguous" || lost?.open > 1
      ? uiText("Mehrere Begegnungen passen. Prüfen aktualisiert die Liste, ohne erneut einzuladen.")
      : uiText("Die Antwort fehlt. Prüfen lädt deine Begegnungen, ohne erneut einzuladen.");
    return action;
  }
  function creationError(a) {
    if (a.bestOf === 1 || a.type === "show" || a.type === "refresh") return "";
    if (a.bestOf !== 3) return uiText("Bitte wähle ein gültiges Format.");
    if (typeof window.go?.main?.Bridge?.CreateBestOfThree !== "function")
      return uiText("Diese Client-Version unterstützt keine Best-of-3-Einladungen.");
    if (!Number.isSafeInteger(current.auth.accountRevision) || current.auth.accountRevision < 1 || current.auth.sessionIssue)
      return uiText("Bitte prüfe deine Portal-Anmeldung für Best-of-3.");
    return "";
  }
  function renderCreation() {
    const a = creation();
    const check = a.type === "check" || a.type === "refresh";
    const error = creationError(a);
    if (a.locked) ui.createFormat.value = String(a.bestOf);
    byId("create-series").hidden = a.bestOf !== 3;
    byId("create-note").hidden = !(error || a.note);
    byId("create-note").textContent = error || a.note;
    byId("create-note").classList.toggle("found", !!a.match);
    byId("create-label").textContent = a.match ? uiText("Begegnung anzeigen") : check ? uiText("Einladung prüfen") : uiText("Begegnung erstellen");
    ui.createButton.firstElementChild.className = "ic ic-" + (check ? "refresh" : "arrow");
    for (const field of ui.createForm.elements) field.disabled = creating || current.busy || !current.auth.signedIn;
    if (a.locked) ui.createFormat.disabled = true;
    if (error) ui.createButton.disabled = true;
  }
  byId("forget-invite").onclick = forgetInvite;
  byId("prepare-invite").onclick = () => {
    if (pendingInvite && current.auth.signedIn && !current.busy)
      invite(pendingInvite.name,pendingInvite.server,pendingInvite.room,pendingInvite.mode);
  };
  for(const button of document.querySelectorAll("[data-view]"))button.addEventListener("click",()=>show(button.dataset.view));

  function node(tag, className, text) {
    const element = document.createElement(tag);
    if (className) element.className = className;
    if (text !== undefined) element.textContent = text;
    return element;
  }

  function badgeClass(state) {
    const known = ["reserved", "paired", "reported", "confirmed", "disputed", "cancelled", "expired"];
    return known.includes(state) ? `badge badge--${state}` : "badge badge--stale";
  }

  function fact(term, value) {
    const wrapper = node("div", "match-fact");
    wrapper.append(node("dt", "", term), node("dd", "", value || "—"));
    return wrapper;
  }

  function actionButton(label, className, handler, busy) {
    const button = node("button", `btn ${className || "btn--secondary"}`, label);
    button.type = "button";
    button.disabled = busy;
    button.addEventListener("click", handler);
    return button;
  }

  const decisionLabels = { confirm: uiText("Ergebnis bestätigen"), dispute: uiText("Widerspruch einlegen"), cancel: uiText("Begegnung absagen") };
  const decisionQuestions = {
    confirm: uiText("Möchtest du das gemeldete Ergebnis wirklich bestätigen?"),
    dispute: uiText("Möchtest du wirklich Widerspruch gegen das Ergebnis einlegen?"),
    cancel: uiText("Möchtest du diese Begegnung wirklich absagen?")
  };

  function focusMatch(match) {
    const card = ui.list.children[current.matches.indexOf(match)];
    if (!card) return;
    card.tabIndex = -1;
    card.focus({preventScroll:true});
    card.scrollIntoView({block:"center",behavior:"instant"});
  }

  // Community resolves the round from the current Home snapshot. Accept
  // only that exact card, even when the list was reordered after loading.
  function showMatch(match, accountRevision) {
    if (activePage !== "community" || invoking || current.busy || current.auth.sessionIssue ||
        !current.auth.signedIn || !accountRevision || accountRevision !== current.auth.accountRevision ||
        !match?.id || !Array.isArray(current.matches) || current.matches.filter(m => m.id === match.id).length !== 1 ||
        !ui.list.children[current.matches.indexOf(match)]) return false;
    show("matches");
    focusMatch(match);
    return true;
  }

  // A portal refresh can move a card. Resolve it from its ID and players at
  // click time. A removed candidate must never redirect to another game.
  let rematchChoice = null;
  function clearRematch() {
    rematchChoice = null;
    byId("rematch-choices").hidden = true;
    byId("rematch-context").textContent = "";
    byId("rematch-options").replaceChildren();
  }
  byId("rematch-dismiss").onclick = () => {
    clearRematch();
    byId("matches-refresh").focus();
  };

  byId("rematch-choices").addEventListener("keydown",event => {
    if (event.key === "Escape" && rematchChoice) {
      event.preventDefault();
      byId("rematch-dismiss").click();
    }
  });

  function currentChoices(choice) {
    if (!choice || choice !== rematchChoice || activePage !== "matches" ||
        choice.owner !== lostInvitations || !current.auth.signedIn) return [];
    const rows = view.rematchCandidates(choice.previous, choice.result, current.matches, current.auth.player);
    if (rows.some((m,i) => m.game !== choice.rows[i].game || m.role !== choice.rows[i].role ||
        m.state !== choice.rows[i].state)) return [];
    return rows;
  }

  function linkedRematch(expected, format, accountRevision) {
    if (activePage !== "community" || invoking || current.busy || !current.auth?.signedIn ||
        !Number.isSafeInteger(accountRevision) || accountRevision < 1 ||
        current.auth.accountRevision !== accountRevision || ![1,3].includes(format)) return false;
    const rows = current.matches?.filter(m => m.id === expected.id);
    const source = rows?.length === 1 && rows[0];
    if (!source || source.tournament || source.state !== "confirmed" ||
        ["game","mode","role","host","opponent","server","room"].some(k => source[k] !== expected[k])) return false;
    rematch(source, { format, accountRevision });
    return true;
  }
  async function rematch(previous, linked) {
    if (invoking || current.busy || !current.auth.signedIn || previous?.state !== "confirmed" ||
        previous.tournament || !current.matches?.includes(previous)) return;
    if (activePage !== "matches") show("matches");
    clearRematch();
    const page = navigation, owner = lostInvitations, revision = current.revision;
    const reply = linked ? await invoke("LinkedRematch",previous.id,linked.format,linked.accountRevision) :
      await invoke("Rematch",previous.id);
    if (!reply || uiText(reply.error) || reply !== current || page !== navigation || owner !== lostInvitations ||
        reply.revision <= revision || !reply.auth.signedIn || reply.busy) return;
    const rows = view.rematchCandidates(previous,reply.rematch,reply.matches,reply.auth.player);
    if (!rows.length) return;
    if (rows.length === 1 && !reply.rematch.unverified) {
      focusMatch(rows[0]);
      return;
    }
    const choice = {owner, previous, result:reply.rematch, rows};
    rematchChoice = choice;
    byId("rematch-context").textContent = (reply.rematch.unverified ? uiText("Portalantwort fehlt. Bitte prüfe die Zuordnung. ") : "") +
      [previous.game,view.serverText(previous.server),previous.room].join(" · ");
    for (const m of rows) {
      const select = actionButton(m.game,"btn--secondary",() => {
        if (invoking || current.busy || !select.isConnected) return;
        const target = currentChoices(choice).find(row => row.id === m.id);
        if (!target) return;
        clearRematch();
        focusMatch(target);
      },false);
      select.append(node("small","",uiText("Host ") + m.host + " · " + uiText(m.stateText)));
      byId("rematch-options").append(select);
    }
    const panel = byId("rematch-choices");
    panel.hidden = false;
    byId("rematch-title").focus({preventScroll:true});
    panel.scrollIntoView({block:"center",behavior:"instant"});
  }

  function matchCard(match, busy, deliveryReports) {
    const actions = view.matchActions(match);
    const item = node("li", `match-card${actions.length ? " match-card--action" : ""}`);
    const head = node("div", "match-card__head");
    const title = node("div", "match-card__title");
    title.append(node("h3", "", match.game || uiText("BnG-Begegnung")));
    const badges = node("div", "match-card__badges");
    badges.append(node("span", badgeClass(match.state), uiText(match.stateText) || match.state || uiText("Unbekannt")));
    badges.append(node("span", match.mode === "roper" ? "mode mode--roper" : "mode", view.modeText(match.mode)));
    if (actions.length) badges.append(node("span", "badge badge--action", uiText("Handlungsbedarf")));
    title.append(badges);
    head.append(title, node("span", "badge badge--pc", uiText(match.roleText) || uiText("Unbekannte Rolle")));

    const facts = node("dl", "match-card__facts");
    facts.append(
      fact(uiText("Server"), match.serverText || view.serverText(match.server)),
      fact(uiText("Raum"), match.room),
      fact(uiText("Gast / PC-Spieler"), match.opponent),
      fact(uiText("Gastgeber"), match.host),
      fact(uiText("Gültig bis"), view.formatTime(match.expires)),
      fact(uiText("App gekoppelt"), match.appPaired ? uiText("Ja") : uiText("Nein"))
    );
    const reports = node("div", "report-grid");
    const hostReport = node("section", "report-card");
    hostReport.append(node("h4", "", uiText("Host-Meldung")), node("p", "", uiText(match.hostReport) || uiText("Noch keine Meldung")));
    const pcReport = node("section", "report-card report-card--pc");
    pcReport.append(node("h4", "", uiText("PC-Meldung")), node("p", "", uiText(match.pcReport) || uiText("Noch keine Meldung")));
    // Go supplies only this account's deliveries. Check the role on this
    // exact card as well, since one player may host and visit different games.
    const self = current.auth.signedIn && current.auth.player?.toLowerCase();
    const host = match.host?.toLowerCase(), guest = match.opponent?.toLowerCase();
    const ownReport = match.role === "host" && self === host ? hostReport :
      match.role === "guest" && self === guest ? pcReport : null;
    if (self && host && guest && host !== guest && ownReport && match.id) {
      const deliveries = deliveryReports.filter(entry => entry.matchId === match.id);
      if (deliveries.length === 1 && !(ownReport === pcReport && deliveries[0].receipt === "host-disputed")) {
        ownReport.append(node("small", "runtime-report", `${uiText("Desktop: ")}${uiText(deliveries[0].statusText)}`));
      }
    }
    reports.append(hostReport, pcReport);
    const comparison = view.compareReports(match);
    if (comparison) reports.append(node("p","report-delta",comparison));

    const hostFacts = node("dl", "host-facts");
    hostFacts.append(fact(uiText("Hoststatus"), uiText(match.hostStateText) || uiText("Kein Hoststatus")));
    if (view.hasHostExpiry(match)) hostFacts.append(fact(uiText("Hoststatus gültig bis"), view.formatTime(match.hostUntil)));

    const buttons = node("div", "actions match-actions");
    if (match.tournament) buttons.append(node("span","tag",uiText("Turnier")));
    else if (match.state === "confirmed") {
      buttons.append(actionButton(uiText("Revanche als Gast"), "", () => item.isConnected && rematch(match), busy));
    }
    if (view.canOpenNetwork(match, current.auth.player)) {
      buttons.append(actionButton(uiText("Im Netzwerk öffnen"), "", () => item.isConnected && openNetwork(match), busy));
    }
    for (const action of actions) {
      if (action === "claim-host") {
        buttons.append(actionButton(uiText("Host übernehmen"), "", () => {
          if (window.confirm(uiText("Möchtest du diesen reservierten Host wirklich für deinen PC übernehmen?"))) invoke("ClaimHost", match.id);
        }, busy));
      } else if (action === "observe") {
        buttons.append(actionButton(uiText("Diese Runde beobachten"), "", () => invoke("StartObservation", match.id), busy));
      } else if (action === "host-presence") {
        buttons.append(actionButton(uiText("Host wartet jetzt im Spiel"), "", () => {
          if (window.confirm(uiText("Bist du jetzt als dieser PC-Host im Spiel und wartest auf den Gast?"))) invoke("ConfirmHostWaiting", match.id);
        }, busy));
      } else {
        buttons.append(actionButton(decisionLabels[action], action === "cancel" ? "btn--danger" : "", () => {
          if (invoking || current.busy) return;
          const question = action === "confirm" && comparison ? comparison + "\n\n" + decisionQuestions[action] : decisionQuestions[action];
          if (window.confirm(question)) invoke("Decision", match.id, action);
        }, busy));
      }
    }
    buttons.append(actionButton(uiText("Details & Meldung"), "btn--secondary", () => {show("community");community.match(match.id);}, busy));
    buttons.append(actionButton(uiText("Im Browser öffnen"), "btn--secondary", () => invoke("OpenMatch", match.id), busy));
    item.append(head, facts, reports, hostFacts, buttons);
    return item;
  }

  const seekDialog = byId("seek-review");
  const seekFormat = bestOf => bestOf === 1 ? uiText("Einzelpartie") : bestOf === 3 ? uiText("Best-of-3 · zwei Siege") : "";
  const seekTerms = seek => [view.modeText(seek.mode),view.serverText(seek.server),seek.room].join(" · ");
  let seekChoice = null;

  // A Home refresh can reorder the list. Only the same player's unique
  // offer, renewal, format and login may keep a pending confirmation.
  function sameSeek({seek, host, portal, revision}) {
    const a = current.auth;
    if (current.busy || !a.signedIn || a.sessionIssue || a.player !== host || a.portal !== portal ||
        a.accountRevision !== revision || !Array.isArray(current.seeking)) return false;
    const rows = current.seeking.filter(s => s && (s.player === seek.player ||
      (typeof s.name === "string" && s.name.toLowerCase() === seek.name.toLowerCase())));
    return rows.length === 1 && ["player","name","mode","server","room","renewed","checked","bestOf","accountRevision"]
      .every(k => rows[0][k] === seek[k]);
  }
  function closeSeek(restore = false) {
    const choice = seekChoice;
    if (!choice) return;
    seekChoice = null;
    if (seekDialog.open) seekDialog.close();
    seekDialog.replaceChildren();
    if (restore && sameSeek(choice)) {
      const rows = view.publicSeeking(current.seeking, choice.host);
      const index = rows.findIndex(s => s.player === choice.seek.player);
      ui.seekingList.children[index]?.querySelector("button")?.focus();
    }
  }
  seekDialog.oncancel = event => { event.preventDefault(); closeSeek(true); };
  seekDialog.onclose = () => { if (!seekDialog.open) closeSeek(); };
  document.addEventListener("visibilitychange", () => { if (document.hidden) closeSeek(); });

  function reviewSeek(choice) {
    const {seek,host,revision} = choice;
    const legacy = seek.checked !== true;
    const pick = !legacy && seek.bestOf === undefined && !choice.bestOf;
    const title = node("h2", "", uiText("Suche von ") + seek.name + uiText(" annehmen?"));
    title.id = "seek-question";
    title.tabIndex = -1;
    const terms = node("p", "", seekTerms(seek));
    terms.id = "seek-place";
    const roles = node("p", "", uiText("Du bist Gastgeber und meldest das Ergebnis. ") + seek.name + uiText(" ist Gast und bestätigt es."));
    roles.id = "seek-roles";
    const condition = node("p", legacy ? "seek-legacy" : "", legacy ?
      uiText("Älteres Portal. Wir prüfen die Suche noch einmal. Ändert sie sich unmittelbar danach, kannst du trotzdem andere Bedingungen annehmen. Die Partielänge ist nicht garantiert.") :
      pick ? uiText("Das Portal liefert die Partielänge nicht mit. Wähle eine Bedingung für deine Zusage.") :
        uiText("Der Client sendet deine Bedingung mit. Das Liga-Portal prüft die Länge. Ältere Portale können die Vorgabe ignorieren."));
    condition.id = "seek-condition";
    const actions = node("div", "actions");
    const active = () => seekChoice === choice && seekDialog.open && seekDialog.contains(actions) &&
      !invoking && activePage === "matches" && !document.hidden && sameSeek(choice);
    const cancel = actionButton(uiText("Abbrechen"), "", () => { if (active()) closeSeek(true); });
    seekDialog.replaceChildren(title, terms, roles, condition);
    if (pick) {
      const formats = node("div", "seek-formats");
      formats.setAttribute("role", "group");
      formats.setAttribute("aria-label", uiText("Partielänge als Bedingung"));
      let selected;
      const review = actionButton(uiText("Auswahl prüfen"), "btn--small", event => {
        if (!active() || event.detail > 1 || !selected) return;
        choice.bestOf = selected;
        reviewSeek(choice);
      }, true);
      for (const length of [1,3]) {
        const button = actionButton(seekFormat(length), "", () => {
          if (!active()) return;
          selected = length;
          for (const b of formats.children) b.setAttribute("aria-pressed", String(b === button));
          review.disabled = false;
        });
        button.setAttribute("aria-pressed", "false");
        button.setAttribute("aria-label", seekFormat(length));
        formats.append(button);
      }
      seekDialog.append(formats);
      actions.append(cancel, review);
    } else {
      const summary = node("div", "seek-length");
      summary.id = "seek-length";
      summary.append(node("span", "", legacy ? uiText("Angabe des älteren Portals") :
        seek.bestOf ? uiText("Vorgegebene Partielänge") : uiText("Deine Bedingung")),
        node("strong", "", seekFormat(choice.bestOf) || uiText("Partielänge unbekannt")));
      seekDialog.append(summary);
      const commit = actionButton(uiText("Verbindlich annehmen"), "btn--small", event => {
        if (event.detail > 1 || !active()) return;
        const expected = legacy ? seek : {...seek, bestOf:choice.bestOf, accountRevision:revision};
        closeSeek();
        if (sameSeek(choice)) invoke("AcceptSeek", host, expected, legacy);
      });
      commit.setAttribute("aria-describedby", "seek-place seek-roles seek-length seek-condition");
      actions.append(cancel, commit);
    }
    seekDialog.append(actions);
    if (!seekDialog.open) seekDialog.showModal();
    title.focus();
  }

  function seekCard(seek, busy, host) {
    const item = node("li", "lobby-card");
    const body = node("div", "lobby-card__body");
    const choice = {seek:{...seek}, host, portal:current.auth.portal, revision:current.auth.accountRevision, bestOf:seek.bestOf};
    const known = seekFormat(seek.bestOf);
    const invalid = !known && seek.bestOf !== undefined;
    const allowed = !invalid && [true,false,undefined].includes(seek.checked) &&
      Number.isSafeInteger(seek.player) && seek.player > 0 && seek.name.trim() &&
      Number.isSafeInteger(seek.renewed) && seek.renewed > 0 && typeof seek.room === "string" && seek.room.trim() &&
      ["bng","roper"].includes(seek.mode) && ["FRAG_NET","NETWORKS_333"].includes(seek.server) &&
      (!seek.checked || (Number.isSafeInteger(choice.revision) && choice.revision > 0 &&
        (seek.accountRevision === undefined || seek.accountRevision === choice.revision))) && sameSeek(choice);
    body.append(node("h3", "", seek.name), node("p", "", seekTerms(seek)),
      node("small", "", invalid ? uiText("Unbekannte Partielänge. Annahme gesperrt.") : seek.checked ?
        known || uiText("Partielänge vor der Zusage wählen") : (known ? known + " · " : "") + uiText("Partielänge nicht garantiert")));
    body.append(node("small", "", `${uiText("Zuletzt erneuert: ")}${view.formatRenewed(seek.renewed)}`));
    const open = actionButton(uiText("Annehmen und hosten"), "", event => {
      if (!allowed || event.detail > 1 || !item.isConnected || invoking || seekChoice || document.hidden ||
          activePage !== "matches" || !sameSeek(choice)) return;
      byId("seek-updated").hidden = true;
      seekChoice = {...choice};
      reviewSeek(seekChoice);
    }, busy || !allowed);
    open.setAttribute("aria-haspopup", "dialog");
    item.append(body, open);
    return item;
  }

  function hostCard(host) {
    const item = node("li", "lobby-card lobby-card--host");
    const body = node("div", "lobby-card__body");
    body.append(node("h3", "", host.game), node("p", "", `${host.android} · ${view.serverText(host.server)} · ${host.room}`));
    body.append(node("small", "", `${uiText("Wartet bis: ")}${view.formatTime(host.until)}`));
    item.append(body, node("span", "badge badge--live", uiText("Wartet")));
    return item;
  }

  function renderOwnSeek(ownSeek) {
    const active = !!ownSeek;
    ui.ownSeekBadge.className = active ? "badge badge--live" : "badge badge--stale";
    ui.ownSeekBadge.textContent = active ? uiText("Suche aktiv") : uiText("Nicht aktiv");
    ui.ownSeekSummary.textContent = active
      ? `${view.modeText(ownSeek.mode)} · ${view.serverText(ownSeek.server)} · ${ownSeek.room}${uiText(" · erneuert ")}${view.formatRenewed(ownSeek.renewed)}`
      : uiText("Du suchst aktuell nicht öffentlich nach einem Spiel.");
    ui.stopSeekButton.hidden = !active;
  }

  function renderObservation(observation, busy) {
    ui.observationPanel.hidden = !observation;
    if (!observation) return;
    ui.observationGame.textContent = observation.game || observation.matchId;
    ui.observationState.textContent = observation.active ? observation.state : uiText("Geschlossen");
    ui.observationState.className = observation.active ? "badge badge--live" : "badge badge--stale";
    ui.observationStatus.textContent = uiText(observation.stateText) || observation.state;
    ui.observationResult.hidden = !observation.result;
    ui.observationResult.textContent = observation.result ? `${uiText("Ergebnis: ")}${uiText(observation.result)}` : "";
    ui.observationReport.hidden = !observation.report;
    ui.observationReport.textContent = observation.report ? uiText(observation.report.statusText) : "";
    ui.observationError.hidden = !observation.error;
    ui.observationError.textContent = uiText(observation.error) || "";
    const timeline = Array.isArray(observation.timeline) ? observation.timeline : [];
    ui.observationTimeline.replaceChildren(...timeline.map((entry) => {
      const item = node("li", "", "");
      item.append(node("strong", "", uiText(entry.text)), node("small", "", ` · ${view.formatTime(entry.at)}`));
      return item;
    }));
    ui.cancelObservationButton.hidden = !observation.active || !observation.canCancel;
    ui.cancelObservationButton.disabled = busy || !observation.canCancel;
  }

  function render(snapshot) {
    if (!snapshot || !snapshot.auth) return;
    // The event for the same revision can arrive after the initiating RPC.
    // Rebuilding the cards should not drop the keyboard focus it just set.
    const focused = activePage === "matches" && current.revision === snapshot.revision &&
      current.auth.player === snapshot.auth.player && current.auth.portal === snapshot.auth.portal &&
      document.activeElement?.parentElement === ui.list
      ? current.matches[Array.prototype.indexOf.call(ui.list.children,document.activeElement)] : null;
    const accountChanged = current.auth.accountRevision !== snapshot.auth.accountRevision ||
      current.auth.player !== snapshot.auth.player || current.auth.portal !== snapshot.auth.portal;
    if (accountChanged || snapshot.auth.sessionIssue !== current.auth.sessionIssue) dismissedIssue = "";
    if (current.auth.signedIn && (!snapshot.auth.signedIn || accountChanged)) {
      forgetInvite();
      ui.createForm.reset();
      lostInvitations = new Map();
      clearRematch();
    }
    current = snapshot;
    if (seekChoice && !sameSeek(seekChoice)) {
      closeSeek();
      byId("seek-updated").hidden = accountChanged || !snapshot.auth.signedIn || !!snapshot.auth.sessionIssue;
      if (!byId("seek-updated").hidden) byId("public-title").focus();
    }
    if (accountChanged || !snapshot.auth.signedIn || snapshot.auth.sessionIssue) byId("seek-updated").hidden = true;
    sessionNotice();
    if (rematchChoice && (current.busy || !currentChoices(rematchChoice).length)) clearRematch();
    for (const entry of snapshot.invitations || [])
      lostInvitations.delete(invitationKey(entry.opponent,entry.mode,entry.server,entry.room));
    for (const [key,lost] of lostInvitations) trackLostInvitation(key,lost);
    renderInvite();
    scheduleHome();
    const signedIn = snapshot.auth.signedIn;
    const matches = Array.isArray(snapshot.matches) ? snapshot.matches : [];
    const seeking = view.publicSeeking(snapshot.seeking, snapshot.auth.player);
    const hosts = Array.isArray(snapshot.hosts) ? snapshot.hosts : [];

    const unverified = signedIn && !!snapshot.auth.sessionIssue;
    ui.authBadge.className = signedIn && !unverified ? "badge badge--live" : "badge badge--stale";
    ui.authBadge.textContent = snapshot.busy ? uiText("Bitte warten …") :
      unverified ? uiText("Unbestätigt") : (signedIn ? uiText("Angemeldet") : uiText("Nicht angemeldet"));
    ui.playerInline.textContent = signedIn ? snapshot.auth.player : "";
    const livePortal = snapshot.auth.portal?.startsWith("https://");
    byId("portal-mode").textContent = !snapshot.auth.portal ? uiText("Portal") : livePortal ? uiText("Live-Portal") : uiText("Lokales Portal");
    ui.portalInline.textContent = snapshot.auth.portal || "";
    ui.loginPanel.hidden = signedIn;
    ui.sessionPanel.hidden = !signedIn;
    for (const panel of [ui.createPanel, ui.seekPanel, ui.publicPanel, ui.hostsPanel]) panel.hidden = !signedIn;
    ui.playerName.textContent = snapshot.auth.player;
    ui.restoreNote.hidden = !snapshot.auth.restored || unverified;
    ui.portalAddress.textContent = snapshot.auth.portal;
    ui.protection.textContent = uiText(snapshot.auth.protection) || uiText("Schutz unbekannt");
    const config = snapshot.config || { available: false, gameFolder: "" };
    if (libraryFolder !== undefined && libraryFolder !== (config.gameFolder || "")) {
      window.LibraryUI?.retire(byId("library"));
      libraryFolder = undefined;
    }
    ui.runtimeConfigPanel.hidden = !config.available;

    ui.loading.hidden = !snapshot.status;
    ui.loading.classList.toggle("notice--loading", snapshot.busy);
    ui.loadingText.textContent = uiText(snapshot.status) || "";
    ui.error.hidden = !snapshot.error;
    ui.errorText.textContent = uiText(snapshot.error) || "";

    for (const element of byId("portal-panels").querySelectorAll("button, input, select")) {
      if (!element.closest("#pilot-info")) element.disabled = snapshot.busy;
    }
    folders.update();
    renderCreation();
    ui.refreshButton.hidden = !signedIn;
    renderObservation(snapshot.observation, snapshot.busy);

    const opponentOptions = (Array.isArray(snapshot.opponents) ? snapshot.opponents : []).map((name) => {
      const option = node("option");
      option.value = name;
      return option;
    });
    ui.opponents.replaceChildren(...opponentOptions);
    renderOwnSeek(snapshot.ownSeek);

    ui.signedOut.hidden = signedIn;
    byId("matches-refresh").textContent = signedIn ? uiText("Aktualisieren") : uiText("Zum Konto");
    byId("matches-refresh").disabled = !!snapshot.busy;
    ui.empty.hidden = !signedIn || snapshot.busy || !!snapshot.error || matches.length !== 0;
    ui.unavailable.hidden = !signedIn || snapshot.busy || !snapshot.error || matches.length !== 0;
    ui.list.replaceChildren(...matches.map((match) => matchCard(match, snapshot.busy, Array.isArray(snapshot.reports) ? snapshot.reports : [])));
    ui.list.hidden = matches.length === 0;
    if (focused && signedIn) {
      const same = matches.filter(m => m.id === focused.id && m.game === focused.game);
      if (same.length === 1) focusMatch(same[0]);
    }
    ui.seekingEmpty.hidden = !signedIn || seeking.length !== 0;
    ui.seekingList.replaceChildren(...seeking.map((seek) => seekCard(seek, snapshot.busy, snapshot.auth.player)));
    ui.hostsEmpty.hidden = !signedIn || hosts.length !== 0;
    ui.hostList.replaceChildren(...hosts.map(hostCard));
    network?.update(snapshot);
    community?.update?.(snapshot);
    if (activePage === "library" && libraryFolder !== (config.gameFolder || "")) show("library");

    if (uiText(snapshot.status) && snapshot.status !== announcedStatus) {
      announcedStatus = uiText(snapshot.status);
      ui.announcer.textContent = uiText(snapshot.status);
    }
  }

  const stateGate = window.BngClientState.createStateGate(render);

  async function invoke(method, ...args) {
    // This synchronous gate closes the double-click gap before the first busy
    // snapshot arrives. The controller independently rejects duplicates too.
    if (invoking || (current.busy && method !== "Snapshot")) return;
    invoking = true;
    const invitation = method === "CreateMatch" || method === "CreateBestOfThree";
    const login = method === "AcceptSeek" ? current.auth : null;
    const stale = () => login && ["player","portal","accountRevision","signedIn","sessionIssue"]
      .some(key => login[key] !== current.auth[key]);
    try {
      const bridge = window.go && window.go.main && window.go.main.Bridge;
      if (!bridge || typeof bridge[method] !== "function") throw new Error(uiText("Desktop-Brücke fehlt"));
      const reply = await bridge[method](...args);
      if (stale()) return;
      if (invitation && !reply?.auth) return null;
      if (stateGate.accept(reply)) return reply;
    } catch (_) {
      if (stale()) return;
      if (invitation) return null;
      render({ ...current, busy: false, error: uiText("Die lokale Desktop-Verbindung ist fehlgeschlagen. Bitte starte die Anwendung neu.") });
    } finally {
      invoking = false;
    }
  }

  ui.loginForm.addEventListener("submit", (event) => {
    event.preventDefault();
    const accessCode = ui.accessCode.value;
    ui.accessCode.value = "";
    if (!accessCode.trim()) { ui.accessCode.focus(); return; }
    invoke("Login", accessCode);
  });
  ui.restoreButton.addEventListener("click", () => invoke("Restore"));
  function openRegistration() {
    if (current.auth.sessionIssue === "expired") dismissedIssue = "expired";
    show("community");
    community.account();
  }
  byId("register-button").addEventListener("click",openRegistration);
  byId("session-register").addEventListener("click", () => {
    if (!current.busy && !current.auth.signedIn && current.auth.sessionIssue === "expired") openRegistration();
  });
  byId("session-action").addEventListener("click", () => {
    if (current.busy || invoking) return;
    if (current.auth.signedIn) {
      if (["check", "unverified"].includes(current.auth.sessionIssue)) invoke("Refresh");
    } else if (current.auth.sessionIssue === "expired") {
      show("account");
      ui.accessCode.focus();
    }
  });
  byId("session-hide").addEventListener("click", () => {
    dismissedIssue = current.auth.sessionIssue;
    sessionNotice();
  });
  ui.logoutButton.addEventListener("click", () => invoke("Logout"));
  ui.refreshButton.addEventListener("click", () => invoke("Refresh"));
  byId("matches-refresh").onclick=()=>current.auth.signedIn?invoke("Refresh"):show("account");
  ui.createForm.addEventListener("input", renderCreation);
  ui.createForm.addEventListener("change", renderCreation);
  ui.createButton.addEventListener("pointerdown", () => {
    const a = creation();
    invitationPress = {owner:lostInvitations,key:a.key,bestOf:a.bestOf,type:a.type,id:a.match?.id};
  });
  ui.createButton.addEventListener("click", event => {
    const before = invitationPress, a = creation();
    invitationPress = null;
    if (event.detail > 1 || (event.detail && before && (before.owner !== lostInvitations ||
        before.key !== a.key || before.bestOf !== a.bestOf || before.type !== a.type || before.id !== a.match?.id))) event.preventDefault();
  });
  ui.createForm.addEventListener("submit", async event => {
    event.preventDefault();
    if (activePage !== "matches" || invoking || creating || current.busy || !current.auth.signedIn) return;
    const a = creation(), owner = lostInvitations;
    if (creationError(a)) return renderCreation();
    if (a.match) {
      focusMatch(a.match);
      return;
    }
    creating = true;
    renderCreation();
    try {
      if (a.type === "refresh") {
        const lost = owner.get(a.key), revision = current.revision;
        const reply = await invoke("Refresh");
        if (lost && owner === lostInvitations && owner.get(a.key) === lost && reply === current &&
            reply.revision > revision && reply.busy === false && !reply.error && Array.isArray(reply.matches) &&
            !lost.open && creation().key === a.key) owner.delete(a.key);
      } else {
        // A snapshot can reach us before the bridge reports a broken reply.
        // Track it now, but only show the fallback if the call actually fails.
        const lost = {known:new Set((current.matches || []).map(m => m.id)),waiting:true,bestOf:a.bestOf};
        if (a.type === "send") owner.set(a.key,lost);
        const reply = a.bestOf === 3 ? await invoke("CreateBestOfThree", ...a.args, current.auth.accountRevision)
          : await invoke("CreateMatch", ...a.args);
        if (owner !== lostInvitations) return;
        if (reply === null && !current.invitations?.some(e => invitationKey(e.opponent,e.mode,e.server,e.room) === a.key)) {
          lost.waiting = false;
          trackLostInvitation(a.key,lost);
          owner.set(a.key,lost);
        } else owner.delete(a.key);
      }
    } finally {
      creating = false;
      renderCreation();
    }
  });
  ui.seekForm.addEventListener("submit", (event) => {
    event.preventDefault();
    invoke("StartSeek", ui.seekMode.value, ui.seekServer.value, ui.seekRoom.value);
  });
  ui.stopSeekButton.addEventListener("click", () => invoke("StopSeek"));
  async function configure(method, ...args) {
    if (invoking || current.busy) return;
    const maySwitch = method === "DetectGameFolder" || args[1].trim() !== (current.config?.gameFolder || "");
    const unlock = maySwitch && window.LibraryUI ? window.LibraryUI.prepareSwitch(byId("library")) : () => {};
    if (!unlock) return;
    try { return await invoke(method, ...args); } finally { unlock(); }
  }
  // Discovery and native browsing only update the draft. Saving is the single
  // operation that can retire a library or change the configured folder.
  const folders = (() => {
    const input = ui.gameFolder, browse = byId("browse-folder-button"), save = byId("save-runtime-button");
    const note = byId("game-folder-note"), choices = byId("game-folder-choices"), check = byId("game-folder-check");
    const labels = {
      ready: "Bereit für Netzwerkpartien",
      missing: "Ordner oder DATA/GAME.DAT fehlt.",
      temporary: "Das ist ein temporäres Rundenprofil. Wähle den ursprünglichen Worms-2-Spielordner.",
      invalid: "Der Spielordner muss ein absoluter Pfad sein.",
      version: "Für Netzwerkpartien brauchst du eine unterstützte Spielversion.",
      provider: "Prüfe den Community-Patch und Worm2NAT für Netzwerkpartien.",
      unavailable: "Der Spielordner konnte nicht geprüft werden.",
      nonlocal: "Wähle einen Ordner auf einem lokalen Laufwerk."
    };
    const sources = {saved:"Im Profil gespeichert", running:"Laufendes Spiel", windows:"Auf diesem PC gefunden", manual:"Manuelle Auswahl"};
    const supports = method => typeof window.go?.main?.Bridge?.[method] === "function";
    const label = status => uiText(labels[status] || labels.unavailable);
    let searched = false, request = 0, pending = "", timer, saving = false;
    let saved, dirty = false, checked = null;
    const selected = () => input.value.trim();
    function hint(text) {
      note.hidden = !text;
      note.textContent = uiText(text);
    }
    function controls() {
      const busy = !!current.busy || saving;
      const waiting = pending === "FindGameFolders" || pending === "BrowseGameFolder";
      const blocked = busy || waiting;
      ui.runtimeConfigForm.setAttribute("aria-busy", String(!!pending || saving));
      ui.detectFolderButton.disabled = browse.disabled = blocked;
      for (const button of choices.children) {
        button.disabled = blocked;
        button.setAttribute("aria-pressed", String(button.value === selected()));
      }
      input.disabled = busy || pending === "BrowseGameFolder";
      save.disabled = blocked || input.getAttribute("aria-invalid") === "true";
      byId("game-folder-draft").hidden = !selected() || selected() === saved;
    }
    function result(item) {
      checked = item;
      check.hidden = !item;
      check.textContent = item ? label(item.status) : "";
      check.dataset.status = item?.status || "";
      // A data-only installation can still serve the library and observation.
      input.setAttribute("aria-invalid", String(["missing","invalid","temporary","nonlocal"].includes(item?.status)));
    }
    function choose(item, explicit) {
      input.value = item.path;
      if (explicit) input.dispatchEvent(new Event("input", {bubbles:true}));
      clearTimeout(timer);
      dirty = selected() !== saved;
      result(item);
      hint("");
      controls();
    }
    function renderChoices(items) {
      const ready = items.filter(item => item.status === "ready");
      if (!dirty && !selected() && ready.length === 1) choose(ready[0], false);
      const match = items.find(item => item.path === selected());
      result(match || null);
      choices.replaceChildren(...items.map(item => {
        const button = node("button", "game-folder-choice");
        button.type = "button";
        button.value = item.path;
        button.dataset.status = item.status;
        button.append(node("b", "", item.path), node("small", "", uiText(sources[item.source] || sources.windows)),
          node("span", "", label(item.status)));
        button.addEventListener("click", () => choose(item, true));
        return button;
      }));
      choices.hidden = items.length === 0 || (items.length === 1 && !!match);
      hint(!items.length ? "Keine Installation gefunden. Wähle den Spielordner selbst aus." :
        !choices.hidden && !match ? "Wähle eine Installation aus." : "");
    }
    async function query(method, ...args) {
      clearTimeout(timer);
      const id = ++request;
      pending = method;
      if (method === "FindGameFolders") {
        searched = true;
        hint("Lokale Installationen werden gesucht …");
      }
      controls();
      try {
        const reply = await bridgeCall(method, ...args);
        if (id !== request || reply?.cancelled) return;
        if (!reply || reply.error) throw Error();
        const item = reply.folders?.[0];
        if (method === "FindGameFolders") {
          renderChoices(reply.folders || []);
          // A manually picked folder can be outside all known search roots.
          // Never keep its previous status when refreshing the search.
          if (selected() && !checked && supports("InspectGameFolder")) {
            await query("InspectGameFolder", selected());
          }
        }
        else if (!item) throw Error();
        else if (method === "BrowseGameFolder") choose(item, true);
        else result(item);
      } catch {
        if (id === request) hint(labels.unavailable);
      } finally {
        if (id === request) {
          pending = "";
          controls();
        }
      }
    }
    function update() {
      const config = current.config || {};
      const path = config.gameFolder || "";
      if (saved !== path) {
        saved = path;
        searched = false;
        request++;
        pending = "";
        if (!dirty || selected() === saved) {
          clearTimeout(timer);
          input.value = saved;
          dirty = false;
          if (checked?.path !== saved) result(null);
        }
      }
      browse.hidden = !supports("BrowseGameFolder");
      controls();
      if (!searched && activePage === "settings" && !current.busy && !saving && config.available && supports("FindGameFolders")) {
        query("FindGameFolders");
      }
    }
    input.addEventListener("input", () => {
      ++request; // A delayed scan or inspection can never replace a later edit.
      pending = "";
      clearTimeout(timer);
      dirty = true;
      result(null);
      hint("");
      controls();
      if (selected() && supports("InspectGameFolder")) {
        timer = setTimeout(() => query("InspectGameFolder", selected()), 350);
      }
    });
    browse.addEventListener("click", () => query("BrowseGameFolder", uiText("Worms-2-Spielordner auswählen")));
    ui.detectFolderButton.addEventListener("click", () => {
      if (supports("FindGameFolders")) query("FindGameFolders");
      else configure("DetectGameFolder");
    });
    ui.runtimeConfigForm.addEventListener("submit", async event => {
      event.preventDefault();
      if (save.disabled || invoking || saving) return;
      saving = true;
      controls();
      try {
        if (selected() && !checked && supports("InspectGameFolder")) {
          await query("InspectGameFolder", selected());
          if (!checked || input.getAttribute("aria-invalid") === "true") return;
        }
        const reply = await configure("SetRuntimeConfig", "", input.value);
        if (reply && !reply.error && reply.config && current === reply) {
          // The controller may have cleaned separators or trailing slashes.
          input.value = reply.config.gameFolder || "";
          dirty = false;
        }
      } finally {
        saving = false;
        update();
      }
    });
    return {update};
  })();

  ui.cancelObservationButton.addEventListener("click", () => invoke("CancelObservation"));

  window.addEventListener("DOMContentLoaded", () => {
    window.PilotInfo.mount({show, bridgeCall});
    network = window.NetworkUI.mount(byId("network"), {
      invoke,bridgeCall,show,invite,rematch,
      match(id){show("community");community.match(id);},
      profile(name){show("community");community?.profile?.(name);}
    });
    globalThis.BngLocale?.guard(() => invoking || current.busy || creating || network.languageBusy?.() || window.LibraryUI?.pending?.(byId("library")));
    render(current);
    if (window.runtime && typeof window.runtime.EventsOn === "function") window.runtime.EventsOn("client:snapshot", stateGate.accept);
    invoke("Snapshot").then(() => {
      if (window.PilotInfo.autoPortal() && typeof window.go?.main?.Bridge?.Restore === "function") invoke("Restore");
    });
  });
})();
