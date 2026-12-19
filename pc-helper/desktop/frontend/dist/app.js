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
    createMode: byId("create-mode"), createFormat: byId("create-format"), createFriendly: byId("create-friendly"),
    createServer: byId("create-server"), createRoom: byId("create-room"),
    createButton: byId("create-button"), opponents: byId("opponent-options"), seekPanel: byId("seek-panel"),
    seekForm: byId("seek-form"), seekMode: byId("seek-mode"), seekServer: byId("seek-server"), seekRoom: byId("seek-room"),
    seekFormat: byId("seek-format"), seekNotice: byId("own-seek-notice"), seekLobby: byId("own-seek-lobby"),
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
  let creating = false, invitationPress, friendlyDraft, lostInvitations = new Map();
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
  // Share one timer and one in-flight read. The private overview precedes
  // details, so a bracket alone never supplies a player's seat or permissions.
  let visibilityCycle = 0, detailAfter = 0;
  function visibleDetail() {
    return activePage === "community" && window.go?.main?.Bridge?.PollDetail && community?.detailPoll?.();
  }
  function waitingForPortal() {
    if (document.hidden || current.busy || current.observation?.active || current.auth?.sessionIssue === "check") return false;
    if (visibleDetail()) return true;
    return current.auth?.signedIn &&
      (activePage === "matches" || openSeries.waiting() ||
       (activePage === "community" && community?.androidCodeVisible?.()) ||
       (activePage === "network" &&
        (network?.waitingInLobby() || current.ownSeek || current.matches?.some(m => ["reserved", "paired", "reported"].includes(m.state)))));
  }
  function scheduleHome() {
    clearTimeout(homeTimer);
    if (polling || !waitingForPortal() || !window.go?.main?.Bridge?.PollHome) return;
    const after = Math.max(current.auth?.signedIn ? pollAfter : 0, visibleDetail() ? detailAfter : 0);
    const wait = Math.min(2147483647, Math.max(20000, after - Date.now()));
    homeTimer = setTimeout(async () => {
      if (!waitingForPortal()) return;
      const detail = visibleDetail(), visit = navigation, cycle = visibilityCycle;
      if (invoking || current.auth?.signedIn && Date.now() < pollAfter ||
          detail && Date.now() < detailAfter) return scheduleHome();
      polling = true;
      try {
        if (current.auth?.signedIn) {
          // Changed lists arrive through the regular client:snapshot gate.
          const delay = await bridgeCall("PollHome", current.revision);
          if (delay > 0) {
            pollAfter = Date.now() + delay * 1000;
            return;
          }
        }
        const ready = () => detail && !invoking && visit === navigation && cycle === visibilityCycle &&
          waitingForPortal() && detail.current();
        if (!ready()) return;
        const revision = current.revision;
        const reply = await bridgeCall("PollDetail", revision, detail.action, detail.id);
        if (reply?.retryAfter > 0) detailAfter = Date.now() + reply.retryAfter * 1000;
        else if (revision === current.revision && ready()) detail.apply(reply);
      } catch {
        // A background failure must not displace the current action or its error.
      } finally {
        polling = false;
        scheduleHome();
      }
    }, wait);
  }
  document.addEventListener("visibilitychange", () => {
    visibilityCycle++;
    scheduleHome();
  });

  function show(page) {
    navigation++;
    openSeries.close();
    closeSeriesReview();
    closeSeek();
    closeRoomSearch();
    if (page !== "matches" && friendlyDraft) clearFriendlyDraft();
    if (page !== "matches") { own.lobby = null; ui.seekLobby.hidden = true; }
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
      community = window.CommunityUI.mount(byId("community"), {invoke:communityCall,snapshot:()=>current,navigation:()=>navigation,
        scheduleHome, tournamentRoom:()=>network?.tournamentRoom?.(),
        prepareRoomTarget(target) {
          const available=()=>activePage==="community"&&!invoking&&!current.busy&&!document.hidden;
          const select=available()&&network?.prepareRoomTarget(target);
          if (!select) return;
          return () => {
            if (!available() || !select()) return false;
            show("network");
            network.focusRoomTarget();
            return true;
          };
        },
        invite:(name,mode)=>invite(name,undefined,undefined,mode),openNetwork,showMatch,linkedRematch,pairedDecision,guestReview});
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
  function clearFriendlyDraft() {
    friendlyDraft = null;
    ui.createForm.reset();
    renderCreation();
  }
  byId("close-friendly").onclick = () => {
    if (!friendlyDraft || creating || invoking || current.busy) return;
    clearFriendlyDraft();
    ui.createOpponent.focus();
  };
  function invite(name,server,room,mode,source) {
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
    friendlyDraft = source ? {game:{...source}, revision:current.auth.accountRevision,
      key:invitationKey(name,mode,server,room), name} : null;
    ui.createFriendly.checked = !!friendlyDraft;
    renderCreation();
    if (friendlyDraft) {
      ui.createPanel.scrollIntoView({block:"center"});
      (ui.createFormat.disabled ? byId("close-friendly") : ui.createFormat).focus({preventScroll:true});
    } else ui.createOpponent.focus();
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
    if (lost.friendly || lost.bestOf === 3) return;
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
    const savedFriendly = entry ? entry.friendly === true : lost?.friendly;
    // This draft can never switch to a regular invitation, including while
    // restoring a receipt for the same opponent, server and room.
    const conflict = friendlyDraft && (entry || lost) && savedFriendly !== true;
    const friendly = !!friendlyDraft || (savedFriendly ?? ui.createFriendly.checked);
    const action = {key,args,bestOf,friendly,conflict,locked:!!(entry || lost),type:"send",note:""};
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
    if (lost?.friendly && lost.open)
      action.note = uiText("Das Portal hat die Einladung noch nicht als Freundschaftsspiel ohne Wertung bestätigt. Prüfe die Begegnungen. Kein erneuter Versand.");
    else if (lost?.bestOf === 3 && lost.open)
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
    if (a.conflict) return uiText("Für diese Paarung liegt bereits eine andere Einladung vor. Prüfe deine Begegnungen.");
    if (friendlyDraft && (a.key !== friendlyDraft.key || a.args[0] !== friendlyDraft.name ||
        (["send","check"].includes(a.type) && !seriesSource(friendlyDraft.game, friendlyDraft.revision))))
      return uiText("Die Runde hat sich geändert. Prüfe den Serienstand erneut.");
    if (a.type === "show" || a.type === "refresh") return "";
    if (a.friendly) {
      if (![1,3].includes(a.bestOf)) return uiText("Bitte wähle ein gültiges Format.");
      if (typeof window.go?.main?.Bridge?.CreateFriendly !== "function")
        return uiText("Diese Client-Version unterstützt keine Freundschaftsspiele.");
      if (!Number.isSafeInteger(current.auth.accountRevision) || current.auth.accountRevision < 1 || current.auth.sessionIssue)
        return uiText("Die Anmeldung hat sich geändert. Aktualisiere die Begegnungen vor der Einladung.");
      return "";
    }
    if (a.bestOf === 1) return "";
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
    if (a.locked) {
      ui.createFormat.value = String(a.bestOf);
      ui.createFriendly.checked = a.friendly;
    }
    byId("create-series").hidden = a.bestOf !== 3;
    byId("create-note").hidden = !(error || a.note);
    byId("create-note").textContent = error || a.note;
    byId("create-note").classList.toggle("found", !!a.match);
    byId("create-label").textContent = a.match ? uiText("Begegnung anzeigen") : check ? uiText("Einladung prüfen") :
      a.friendly ? uiText("Ohne Wertung einladen") : uiText("Begegnung erstellen");
    ui.createButton.firstElementChild.className = "ic ic-" + (check ? "refresh" : "arrow");
    for (const field of ui.createForm.elements) field.disabled = creating || current.busy || !current.auth.signedIn;
    byId("create-tag").hidden = !!friendlyDraft;
    byId("close-friendly").hidden = !friendlyDraft;
    byId("close-friendly").disabled = creating || current.busy || !current.auth.signedIn;
    if (friendlyDraft) {
      ui.createFriendly.checked = true;
      for (const field of [ui.createOpponent,ui.createServer,ui.createRoom,ui.createMode,ui.createFriendly])
        field.disabled = true;
    }
    if (a.locked) ui.createFormat.disabled = ui.createFriendly.disabled = true;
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
    // The portal names these two icon styles differently from the API.
    if (state === "reserved") return "badge badge--coupled";
    if (state === "confirmed") return "badge badge--rated";
    const known = ["paired", "reported", "disputed", "cancelled", "expired"];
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

  // The series read publishes fresh Home snapshots. Bind to the original
  // visit, account and exact round, not a DOM node or the list position.
  function pairedDecision(match) {
    const page = navigation, {accountRevision,player,portal} = current.auth;
    const clear = m => m.state === "paired" && m.role === "guest" && m.opponent === player &&
      m.actions?.includes("cancel") && m.appPaired === false && (!m.hostState || m.hostState === "closed") &&
      !m.hostUntil && m.winner == null && m.pcWinner == null && m.seconds == null && m.pcSeconds == null;
    return data => {
      const {auth,observation:o} = current;
      const rows = current.matches?.filter(m => m.id === match.id);
      if (page !== navigation || !accountRevision || auth.accountRevision !== accountRevision || !auth.signedIn || auth.portal !== portal ||
          auth.sessionIssue || auth.player !== player || current.busy || o?.active || current.reports?.some(r => r.matchId === match.id) ||
          (o?.matchId === match.id && (o.result || o.report)) || rows?.length !== 1 || !clear(match) || !clear(rows[0]) ||
          ["mode","game","host","server","room"].some(k => match[k] !== rows[0][k]) || !!match.tournament !== !!rows[0].tournament) return "";
      if (!data) return "check";
      if (data.action !== "round-series" || data.id !== match.id) return "";
      const s = data.series;
      if (s === undefined && data.canCancelPaired === true) return "cancel";
      return !data.canCancelPaired && s?.matchId === match.id && s.mode === match.mode && s.state === "open" &&
        s.paused === false ? "series" : "";
    };
  }

  async function checkInterruption(match) {
    if (invoking || activePage !== "matches") return;
    const decide = pairedDecision(match);
    const account = current.auth.accountRevision;
    if (!decide()) return;
    invoking = true;
    let reply;
    try { reply = await bridgeCall("Community", {action:"round-series",id:match.id,mode:match.mode}); }
    catch { /* A failed read never authorizes a cancellation. */ }
    finally { invoking = false; }
    if (!decide()) return;
    const route = !reply?.error && decide(reply?.data);
    if (route === "series") {
      show("community");
      community.match(match.id);
    } else if (route === "cancel") {
      if (window.confirm(decisionQuestions.cancel) && decide(reply.data) === "cancel") invoke("Decision", match.id, "cancel", "paired", account);
    } else {
      ui.errorText.textContent = uiText("Die Runde hat sich geändert. Bitte prüfe die Begegnung erneut.");
      ui.error.hidden = false;
    }
  }

  function focusMatch(match) {
    const card = ui.list.children[current.matches.indexOf(match)];
    if (!card) return;
    card.tabIndex = -1;
    card.focus({preventScroll:true});
    card.scrollIntoView({block:"center",behavior:"instant"});
  }

  // Only a direct command reply can move focus. A background Home event may
  // contain several similar reservations or arrive after a page change.
  function afterReservation({role, name, mode, server, room, claim}) {
    const page = navigation, {auth,revision} = current;
    return reply => {
      if (!reply || reply !== current || reply.revision <= revision || reply.error || reply.busy ||
          page !== navigation || activePage !== "matches" || document.hidden || !auth.accountRevision ||
          !auth.signedIn || auth.sessionIssue || !reply.auth.signedIn || reply.auth.sessionIssue ||
          ["accountRevision","player","portal"].some(k => auth[k] !== reply.auth[k])) return;
      const id = claim?.id || reply.focusMatchId;
      if (!id || !Array.isArray(reply.matches)) return;
      const rows = reply.matches.filter(m => m.id === id);
      const m = rows.length === 1 && rows[0];
      if (!m || !m.game || m.mode !== mode || m.server !== server || m.room !== room || m.role !== role ||
          (role === "host" ? m.host : m.opponent) !== auth.player ||
          (role === "host" ? m.opponent : m.host)?.toLowerCase() !== name.toLowerCase()) return;
      if (claim ? m.game !== claim.game || !!m.tournament !== !!claim.tournament || !view.canOpenNetwork(m, auth.player)
                : m.tournament || !["reserved","paired","reported"].includes(m.state)) return;
      focusMatch(m);
    };
  }

  function reviewLobbyMatch(match, accountRevision) {
    if (activePage !== "network" || invoking || current.busy || !current.auth.signedIn || current.auth.sessionIssue ||
        !accountRevision || current.auth.accountRevision !== accountRevision || !current.matches?.includes(match)) return;
    show("matches");
    focusMatch(match);
  }

  // Network and Home snapshots arrive independently. Only the two
  // visible report surfaces need updates, never a new portal request.
  const guestReviews = new Set();
  function syncGuestReviews() {
    for (const review of guestReviews) {
      if (!review.panel.isConnected) guestReviews.delete(review);
      else review.sync();
    }
  }
  function guestReview(m, holder, comparison) {
    if (!["bng","roper"].includes(m.mode) || m.state !== "reported" || m.role !== "guest") return;
    if (holder.isConnected) syncGuestReviews();
    const panel = node("div", "report-delta guest-review");
    panel.setAttribute("role","status");
    panel.hidden = true;
    holder.append(panel);
    let shown = null, stale = false;
    const review = {
      panel,
      sync() {
        if (stale) return;
        const next = network?.cardReview?.(m) ?? null;
        if (next?.key === shown?.key) return;
        // Do not silently replace what a guest was about to confirm.
        if (shown) {
          stale = true;
          shown = null;
          if (comparison) comparison.remove();
          panel.classList.add("guest-review--warning");
          panel.textContent = uiText("Bitte prüfe die Begegnung erneut.");
          if (review.confirm) review.confirm.disabled = true;
          return;
        }
        shown = next;
        if (comparison && !view.compareReports(m,next)) comparison.remove();
        panel.hidden = false;
        panel.classList.toggle("guest-review--warning",shown.warning);
        panel.replaceChildren(...shown.lines.map(line => node("p","",line)));
      },
      read() { review.sync(); return stale ? false : shown; }
    };
    guestReviews.add(review);
    review.sync();
    return review;
  }

  // The local result may have a different clock. Only bind the two portal
  // reports the guest saw, including any missing guest report.
  function shownReview(m, account) {
    return {accountRevision:account,game:m.game,winner:m.winner??null,seconds:m.seconds??null,
      pcWinner:m.pcWinner??null,pcSeconds:m.pcSeconds??null};
  }

  function reviewResult(event,match,stillHere,action="confirm",accepted) {
    const account=current.auth.accountRevision;
    const available=()=>activePage==="network"&&!invoking&&!current.busy&&current.auth.signedIn&&
      !current.auth.sessionIssue&&account&&account===current.auth.accountRevision&&current.matches?.includes(match)&&stillHere();
    if(event.detail>1||!available()||!["confirm","dispute"].includes(action)||
      !view.matchActions(match).includes(action))return;
    const report=view.confirmationReport(match,current.auth.player);
    if(!report)return;
    const shown=shownReview(match,account);
    const local=network?.resultReview?.(match);
    const question=[view.compareReports(match,local),local?.lines.join("\n"),report,decisionQuestions[action]].filter(Boolean).join("\n\n");
    if(window.confirm(question)&&available()&&network?.resultReview?.(match)?.key===local?.key){
      accepted?.();
      invoke("ReviewGuest",match.id,action,shown);
    }
  }

  // This entry point deliberately works with no earlier result in memory.
  // Read the personal league list only on demand, once per selected mode.
  function currentCupCard(row, account) {
    const auth = current.auth;
    if (!auth?.signedIn || !auth.player || auth.sessionIssue || !Number.isSafeInteger(account) ||
        account < 1 || account !== auth.accountRevision || !Array.isArray(current.matches) ||
        !window.CommunityUI?.roundID(row?.id) ||
        ![row.game,row.room,row.host,row.opponent].every(v => typeof v === "string" && v.trim()) ||
        row.host.toLowerCase() === row.opponent.toLowerCase() ||
        !["bng","roper"].includes(row.mode) || !["FRAG_NET","NETWORKS_333"].includes(row.server) ||
        !["reserved","paired","reported","confirmed"].includes(row.state) ||
        !(row.role === "host" && auth.player === row.host || row.role === "guest" && auth.player === row.opponent)) return false;
    const rows = current.matches.filter(m => m.id === row.id);
    return rows.length === 1 && rows[0].tournament === true && !!rows[0].appPaired === !!row.appPaired &&
      ["game","mode","role","host","opponent","room","server","state"].every(key => rows[0][key] === row[key]);
  }
  function openCupCard(row, account, tournamentId) {
    if (!currentCupCard(row, account)) return;
    show("community");
    const page = navigation;
    community.tournament(row,account,() => navigation === page && !document.hidden &&
      currentCupCard(row, account),tournamentId);
  }

  function seriesStep(m) {
    if ((m.hostState || m.hostUntil) &&
        !(m.hostState === "waiting" && Date.parse(m.hostUntil) > Date.now())) return "";
    if (view.canOpenNetwork(m,current.auth.player)) return "network";
    return m.state === "reserved" && m.role === "host" && !m.appPaired &&
      Date.parse(m.expires) > Date.now() && view.matchActions(m).includes("claim-host") ? "claim" : "";
  }
  function seriesStatus(badge, m) {
    badge.className = badgeClass(m.state);
    badge.textContent = m.state === "reserved" ? uiText("Reserviert") : m.appPaired === true ?
      uiText("Android gekoppelt") : m.appPaired === false ? uiText("PC gekoppelt") : uiText("Gekoppelt");
  }
  // Both entry points use the current game, never the previous host device.
  // The series and the current account have already been joined by openSeriesCard.
  function seriesRoundReady(m, strictPair) {
    if (!m || m.tournament || !["reserved","paired"].includes(m.state) ||
        m.winner != null || m.pcWinner != null || m.seconds != null || m.pcSeconds != null ||
        !(Date.parse(m.expires) > Date.now()) || current.reports?.some(r=>r.matchId === m.id) ||
        m.hostState === "closed" || m.hostState === "playing" ||
        m.appPaired != null && typeof m.appPaired !== "boolean" ||
        m.appPaired && !(m.mode === "bng" && m.role === "guest" && m.state === "paired")) return false;
    if (m.state === "reserved") {
      const action = m.role === "host" ? "claim-host" : "cancel";
      return !m.hostState && !m.hostUntil && Array.isArray(m.actions) &&
        m.actions.length === 1 && m.actions[0] === action;
    }
    if (strictPair || m.appPaired) {
      const required = [m.role === "host" ? "host-presence" : "cancel"];
      if (m.mode === "bng") required.push("observe");
      if (!Array.isArray(m.actions) || m.actions.length !== required.length ||
          !required.every(action=>m.actions.includes(action))) return false;
      if ((m.hostState || m.hostUntil) &&
          !(m.hostState === "waiting" && Date.parse(m.hostUntil) > Date.now())) return false;
    }
    return !!seriesStep(m);
  }
  // Both series entry points require a fresh Home and a separate decision.
  // A lost claim receipt is not authority to open or to repeat the claim.
  async function claimSeries(s, target, revision, eligible) {
    const fresh = current;
    const yes = window.confirm(uiText("Möchtest du diesen reservierten Host wirklich für deinen PC übernehmen?")+
      "\n"+target.game+" · "+target.opponent+" · "+seekTerms(target));
    if (!yes) return {cancelled:true};
    if (current !== fresh || current.busy || invoking || !eligible(view.openSeriesCard(current,s,target))) return {};
    const reply = await invoke("ClaimSeriesHost",target.id,revision);
    const paired = reply && reply === current && !reply.busy && !reply.error &&
      reply.revision > fresh.revision && view.openSeriesCard(reply,s,target);
    if (!paired || paired.appPaired || !view.canOpenNetwork(paired,reply.auth.player)) return {error:reply?.error};
    return {paired};
  }

  const openSeries = (() => {
    const trigger = byId("open-series"), dialog = byId("open-series-review");
    const list = byId("open-series-list"), dismiss = byId("open-series-close");
    const reload = byId("open-series-reload");
    const modes = [...dialog.querySelectorAll("[data-series-mode]")];
    const changed = uiText("Die Runde hat sich geändert. Prüfe den Serienstand erneut.");
    let active, expiryTimer;
    // The secret belongs to the outer dialog, outside the live series list.
    const android = window.CommunityUI?.androidPairing?.(dialog,{
      invoke:bridgeCall, snapshot:()=>current, navigation:()=>navigation, scheduleHome,
      blocked:()=>invoking || !live(active) || active.pending,
      notify:message=>{ if (live(active)) invalidate(active,message); }
    });

    function close() {
      clearTimeout(expiryTimer);
      active = null;
      android?.retire();
      if (dialog.open) dialog.close();
      list.replaceChildren();
    }
    function allowed() {
      const a = current.auth;
      return a?.signedIn && a.player && !a.sessionIssue && Number.isSafeInteger(a.accountRevision) && a.accountRevision > 0;
    }
    function live(review) {
      return review && review === active && dialog.open && !document.hidden && allowed() &&
        review.page === navigation && review.player === current.auth.player &&
        review.portal === current.auth.portal && review.revision === current.auth.accountRevision;
    }
    function busy(review, pending) {
      review.pending = pending;
      for (const b of [...modes,reload,...list.querySelectorAll("button")])
        b.disabled = pending || !!current.busy;
    }
    function step(m,ready) {
      if (m.tournament) return "cup";
      // Older PC cards can omit both fields. Preserve their existing PC
      // selector without inferring a device or granting code access.
      if (!ready && (m.expires != null || m.appPaired != null)) return "";
      return network?.canSelectSeries() ? seriesStep(m) : "";
    }
    function canReadCode(m,ready) {
      return ready && m.mode === "bng" && m.role === "guest" && m.state === "reserved" &&
        m.appPaired === false && !current.observation?.active && network?.canSelectSeries();
    }
    function invalidate(review, message = changed) {
      clearTimeout(expiryTimer);
      android?.retire();
      review.rows = [];
      list.textContent = message;
      busy(review,false);
    }
    function check() {
      trigger.hidden = !allowed();
      trigger.disabled = !!current.busy;
      if (!active) return;
      if (!live(active)) return close();
      if (!active.pending) syncCards(active);
      busy(active,active.pending);
    }
    function waiting() {
      return live(active) && (android?.visible() || active.rows.some(({m}) =>
        !m.tournament && ["reserved","paired"].includes(m.state) && m.hostState !== "closed" &&
        Date.parse(m.expires) > Date.now()));
    }
    // An unchanged Home snapshot need not emit an event. Expire the visible
    // card locally, without an extra portal request or a second polling loop.
    function scheduleExpiry(review) {
      clearTimeout(expiryTimer);
      const now = Date.now();
      let next = Infinity;
      for (const {m} of review.rows) {
        if (m.tournament || !["reserved","paired"].includes(m.state)) continue;
        for (const at of [Date.parse(m.expires),Date.parse(m.hostUntil)])
          if (at > now) next = Math.min(next,at);
      }
      if (Number.isFinite(next)) expiryTimer = setTimeout(check,Math.min(2147483647,next-now));
    }
    function syncCards(review) {
      android?.update();
      for (const [i,candidate] of review.rows.entries()) {
        const {s,m} = candidate;
        const cardNow = view.openSeriesCard(current,s,m);
        if (!cardNow) return invalidate(review);
        const ready = seriesRoundReady(cardNow,true);
        if (cardNow.appPaired !== m.appPaired &&
            !(candidate.ready && m.state === "reserved" && ready && cardNow.state === "paired"))
          return invalidate(review);
        // An idle guest can see the host arrive without losing the dialog.
        // Replace only the affected row, never change a live button's action.
        if (candidate.step !== step(cardNow,ready) || m.state !== cardNow.state ||
            candidate.ready !== ready || candidate.canRead !== canReadCode(cardNow,ready) ||
            m.expires !== cardNow.expires || m.hostState !== cardNow.hostState || m.hostUntil !== cardNow.hostUntil ||
            candidate.waiting !== (cardNow.hostState === "waiting" && Date.parse(cardNow.hostUntil) > Date.now())) {
          const focus = list.children[i].contains(document.activeElement) && document.activeElement;
          const replacement = {s,m:cardNow};
          review.rows[i] = replacement;
          list.children[i].replaceWith(card(review,replacement,i));
          if (focus) {
            const buttons = [...list.children[i].querySelectorAll("button")];
            (buttons.find(b=>b.textContent === focus.textContent) || list.children[i].querySelector(".btn--primary"))?.focus();
          }
        }
      }
      scheduleExpiry(review);
    }
    async function follow(review, candidate, event, intent = "card") {
      if (!live(review) || review.pending || current.busy || invoking || android?.reading() || android?.visible() || event.detail > 1 ||
          !event.currentTarget.isConnected || !review.rows.includes(candidate)) return;
      const {s,m} = candidate;
      const eligible = target => target && (!m.tournament || target.state === m.state &&
        currentCupCard(target, review.revision) && !!target.appPaired === !!m.appPaired) && (intent === "card" ||
        (step(target,seriesRoundReady(target,true)) === intent && target.appPaired === m.appPaired &&
          (intent !== "claim" || target.expires === m.expires)));
      if (!eligible(view.openSeriesCard(current,s,m))) return check();
      const revision = current.revision;
      busy(review,true);
      const fresh = await invoke("Refresh");
      if (!live(review)) return;
      const target = fresh && fresh === current && !fresh.busy && !fresh.error &&
        fresh.revision > revision && view.openSeriesCard(fresh,s,m);
      if (!eligible(target)) return invalidate(review);
      if (intent === "card") {
        show("matches");
        focusMatch(target);
        return;
      }
      if (target.tournament) {
        if (intent === "cup") openCupCard(target,review.revision,s.tournamentId);
        return;
      }
      if (intent === "network") {
        if (!openNetwork(target)) invalidate(review);
        return;
      }
      const result = await claimSeries(s,target,review.revision,row => live(review) && eligible(row));
      if (!live(review)) return;
      if (result.cancelled) {
        busy(review,false);
        return check();
      }
      if (!result.paired || view.openSeriesCard(current,s,m) !== result.paired ||
          step(result.paired,seriesRoundReady(result.paired,true)) !== "network")
        return invalidate(review,uiText(result.error) || changed);
      const index = review.rows.indexOf(candidate);
      busy(review,false);
      check();
      list.children[index]?.querySelector(".btn--primary")?.focus();
    }
    function card(review, candidate, index) {
      const {s,m} = candidate;
      const row = node("section","open-series-card");
      const info = node("div","series-info");
      const game = node("strong","",m.game);
      game.id = "open-series-game-" + index;
      info.append(game,node("span","tag",uiText("Best-of-3")));
      if (m.tournament) info.append(node("span","tag",uiText("Turnier")));
      const ready = candidate.ready = seriesRoundReady(m,true);
      const description = [game.id];
      if (ready) {
        const status = node("span");
        seriesStatus(status,m);
        status.classList.add("open-series-status");
        status.id = "open-series-status-" + index;
        info.append(status);
        description.push(status.id);
      }
      const score = node("p","open-series-score",m.host+" "+s.hostWins+" : "+s.guestWins+" "+m.opponent+
        (s.draws ? " · "+uiText("Remis")+" "+s.draws : ""));
      const role = node("p","",(m.role === "host" ? uiText("Du bist Gastgeber") : uiText("Du bist Gast"))+
        " · "+(s.rated ? uiText("Gewertet") : uiText("Ohne Wertung")));
      role.id = "open-series-role-" + index;
      description.push(role.id);
      row.append(info,score,role,node("p","meta",seekTerms(m)));
      candidate.waiting = m.hostState === "waiting" && Date.parse(m.hostUntil) > Date.now();
      const hostStatus = view.hostPresence(m);
      if (hostStatus) {
        const line = node("p","meta open-series-presence",hostStatus);
        line.id = "open-series-presence-" + index;
        row.append(line);
        description.push(line.id);
      }
      if (m.state === "reserved" && m.role === "guest")
        row.append(node("p","meta",uiText("Der Gastgeber muss die Partie noch übernehmen.")));
      const buttons = node("div","series-actions");
      const next = candidate.step = step(m,ready);
      function add(label, intent, primary) {
        const button = actionButton(label,primary ? "btn--primary" : "btn--secondary",
          e=>follow(review,candidate,e,intent),false);
        button.setAttribute("aria-describedby",description.join(" "));
        buttons.append(button);
      }
      add(uiText("Zur aktuellen Runde"),"card",!next);
      if (next === "cup") add(uiText("Zum Turnier"),next,true);
      else if (next) add(next === "network" ? uiText("Im Netzwerk öffnen") : uiText("Host übernehmen"),next,true);
      candidate.canRead = canReadCode(m,ready);
      if (candidate.canRead) {
        const code = android?.offer(m,null,()=>{
          if (!live(review) || !review.rows.includes(candidate)) return false;
          const fresh = view.openSeriesCard(current,s,m);
          return canReadCode(fresh,seriesRoundReady(fresh,true));
        });
        if (code) {
          code.className = "btn btn--secondary";
          code.setAttribute("aria-describedby",description.join(" "));
          buttons.append(code);
        }
      }
      row.append(buttons);
      return row;
    }
    function choices(mode, data) {
      if (data?.action !== "open-series") return null;
      const {openSeries:regular = [], openCupSeries:cups = []} = data;
      if (!Array.isArray(regular) || !Array.isArray(cups)) return null;
      const ids = new Set(), rows = [];
      for (const [i,s] of [...regular,...cups].entries()) {
        const cup = i >= regular.length;
        if (!s || s.mode !== mode || s.state !== "open" || s.paused !== false || s.bestOf !== 3 ||
            (cup ? s.kind !== "cup" || !window.CommunityUI.roundID(s.tournamentId) || ids.has(s.tournamentId) ||
                current.matches?.some(m => m.id === s.tournamentId)
              : !["regular","friendly","rematch","title","formal","qualifier"].includes(s.kind) ||
                (s.kind === "friendly" && s.rated !== false) || s.tournamentId !== undefined) ||
            typeof s.rated !== "boolean" || ![0,1].includes(s.hostWins) || ![0,1].includes(s.guestWins) ||
            !Number.isSafeInteger(s.draws) || s.draws < 0 ||
            (s.id === s.matchId && (s.hostWins || s.guestWins || s.draws)) ||
            !window.CommunityUI.roundID(s.id) || !window.CommunityUI.roundID(s.matchId) ||
            ids.has(s.id) || ids.has(s.matchId)) return null;
        if (cup) ids.add(s.tournamentId);
        ids.add(s.id);
        ids.add(s.matchId);
        const m = view.openSeriesCard(current,s);
        if (!m) return null;
        rows.push({s,m});
      }
      return rows;
    }
    async function load(mode, refresh = false) {
      const review = active;
      if (!live(review) || review.pending || invoking || current.busy) return;
      clearTimeout(expiryTimer);
      android?.retire();
      review.mode = mode;
      review.rows = [];
      for (const b of modes) b.setAttribute("aria-pressed",String(b.dataset.seriesMode === mode));
      list.textContent = uiText("Serienstand wird geprüft …");
      busy(review,true);
      try {
        if (refresh) {
          const fresh = await invoke("Refresh");
          if (!live(review)) return;
          if (!fresh || fresh !== current || fresh.error || fresh.busy) {
            list.textContent = changed;
            return;
          }
        }
        const reply = await bridgeCall("Community",{action:"open-series",mode,accountRevision:review.revision});
        if (!live(review)) return;
        const rows = !reply?.error && choices(mode,reply?.data);
        if (!rows) {
          list.textContent = uiText(reply?.error) || changed;
          return;
        }
        review.rows = rows;
        if (rows.length) list.replaceChildren(...rows.map((r,i)=>card(review,r,i)));
        else list.textContent = uiText("Keine laufende Best-of-3-Serie in diesem Modus.");
      } catch {
        if (live(review)) list.textContent = uiText("Für diese Runde ist kein Serienstand verfügbar.");
      } finally {
        if (live(review)) {
          busy(review,false);
          scheduleExpiry(review);
          scheduleHome();
        }
      }
    }
    trigger.onclick = event => {
      if (!allowed() || active || document.hidden || current.busy || invoking || event.detail > 1) return;
      const {accountRevision:revision,player,portal} = current.auth;
      active = {revision,player,portal,page:navigation,rows:[]};
      dialog.showModal();
      dismiss.focus();
      const hasGame = mode => current.matches?.some(m => view.openSeriesCard(current,
        {mode,id:m.id,matchId:m.id,kind:m.tournament ? "cup" : "regular"}));
      load(!hasGame("bng") && hasGame("roper") ? "roper" : "bng");
    };
    for (const b of modes) b.onclick = e => {
      if (e.detail <= 1 && active?.mode !== b.dataset.seriesMode) load(b.dataset.seriesMode);
    };
    reload.onclick = e => { if (active && e.detail <= 1) load(active.mode,true); };
    dismiss.onclick = close;
    dialog.oncancel = e => { e.preventDefault(); close(); };
    dialog.onclose = () => { if (!dialog.open) close(); };
    document.addEventListener("visibilitychange", () => { if (document.hidden) close(); });
    return {check,close,waiting};
  })();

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

  // Narrower windows wrap the forms above the chooser. Keep only the
  // focused choice in view if the whole panel no longer fits.
  window.addEventListener("resize", () => {
    if (!rematchChoice || activePage !== "matches" || document.hidden) return;
    const panel = byId("rematch-choices"), focus = document.activeElement;
    if (panel.hidden || !panel.contains(focus)) return;
    const target = panel.getBoundingClientRect().height <= innerHeight ? panel : focus;
    target.scrollIntoView({block:"nearest",inline:"nearest",behavior:"instant"});
  });

  function currentChoices(choice) {
    if (!choice || choice !== rematchChoice || activePage !== "matches" ||
        choice.owner !== lostInvitations || !current.auth.signedIn) return [];
    const rows = view.rematchCandidates(choice.previous, choice.result, current.matches, current.auth.player);
    if (rows.some((m,i) => m.game !== choice.rows[i].game || m.role !== choice.rows[i].role ||
        m.state !== choice.rows[i].state)) return [];
    return rows;
  }

  function seriesSource(expected, accountRevision) {
    if (!current.auth?.signedIn || current.auth.sessionIssue || !Number.isSafeInteger(accountRevision) ||
        accountRevision < 1 || current.auth.accountRevision !== accountRevision) return null;
    const rows = current.matches?.filter(m => m.id === expected.id);
    const source = rows?.length === 1 && rows[0];
    if (!source || source.tournament || source.state !== "confirmed" || !!source.appPaired !== !!expected.appPaired ||
        !!source.friendly !== !!expected.friendly ||
        !(source.role === "host" && source.host === current.auth.player ||
          source.role === "guest" && source.opponent === current.auth.player) ||
        ["game","mode","role","host","opponent","server","room","winner"].some(k => source[k] !== expected[k])) return null;
    return source;
  }
  function linkedRematch(expected, format, accountRevision) {
    if (activePage !== "community" || invoking || current.busy || ![1,3].includes(format)) return false;
    const source = seriesSource(expected, accountRevision);
    if (!source) return false;
    rematch(source, { format, accountRevision });
    return true;
  }

  // Keep the result or Home card underneath the dialog. The series read may
  // publish new snapshots before its reply, so re-resolve by ID, not DOM node.
  const seriesDialog = byId("series-review");
  let seriesReview;
  const seriesAndroid = window.CommunityUI?.androidPairing?.(seriesDialog,{
    invoke:bridgeCall, snapshot:()=>current, navigation:()=>navigation, scheduleHome,
    blocked:()=>invoking || !seriesDialog.open || !seriesReview || seriesReview.pending,
    notify:error=>seriesReview?.changed?.(error)
  });
  const readingNextCode = () => seriesAndroid?.reading() || seriesAndroid?.visible();
  function closeSeriesReview() {
    if (!seriesReview) return;
    clearTimeout(seriesReview.expiry);
    seriesReview = null;
    seriesAndroid?.retire();
    if (seriesDialog.open) seriesDialog.close();
    seriesDialog.replaceChildren();
  }
  function checkSeriesReview() {
    if (seriesReview && !seriesReview.source()) closeSeriesReview();
    else seriesReview?.syncNext?.();
  }
  seriesDialog.oncancel = event => { event.preventDefault(); closeSeriesReview(); };
  seriesDialog.onclose = () => { if (!seriesDialog.open) closeSeriesReview(); };
  document.addEventListener("visibilitychange", () => { if (document.hidden) closeSeriesReview(); });

  // The completed round stays visible until the player explicitly chooses
  // the verified successor. Never derive a match ID from the score or name.
  function resultNext(review, source, data, fallback, live) {
    const s = data.series;
    const bngGuest = source.mode === "bng" && source.role === "guest";
    if (!fallback || data.nextRoundReady !== true || !s || s.state !== "open" || s.paused !== false ||
        (s.kind !== "regular" && !(s.kind === "rematch" && s.rated === true) && !(s.kind === "friendly" && s.rated === false)) ||
        (source.appPaired && !bngGuest) || s.bestOf !== 3 || s.mode !== source.mode || typeof s.rated !== "boolean" ||
        ![0,1].includes(s.hostWins) || ![0,1].includes(s.guestWins) || !Number.isSafeInteger(s.draws) || s.draws < 0 ||
        !window.CommunityUI.roundID(s.id) || !window.CommunityUI.roundID(s.matchId) ||
        s.id === s.matchId || s.matchId === source.id || (s.id !== source.id) !== (data.previousRound === true) ||
        data.lastRoundRematch || data.canCancelPaired || s.tournamentId != null) return;
    const initial = view.openSeriesCard(current,s);
    if (!initial || initial.game === source.game ||
        ["role","host","opponent","server","room"].some(k=>initial[k] !== source[k])) return;
    function resolve() {
      const row = view.openSeriesCard(current,s,initial);
      return seriesRoundReady(row,source.appPaired || s.kind === "rematch") ? row : null;
    }
    if (!resolve()) return;
    const block = node("section","open-series-card");
    block.id = "series-next";
    const info = node("div","series-info"), title = node("strong","",initial.game);
    title.id = "series-next-game";
    info.append(title,node("span","tag",uiText("Nächste Runde")));
    const pairing = node("div","series-info");
    const host = node("span","meta",uiText("Gastgeber")+" · "+initial.host);
    const status = node("span","");
    host.id = "series-next-host";
    status.id = "series-next-status";
    pairing.append(host,status);
    const presence = node("p","meta");
    presence.id = "series-next-presence";
    const description = [title.id,host.id,status.id].join(" ");
    const buttons = node("div","series-actions");
    fallback.replaceWith(block);
    fallback.classList.add("btn--secondary");
    buttons.append(fallback);
    block.append(info,pairing,presence,buttons);
    let displayed;
    function changed(error) {
      clearTimeout(review.expiry);
      seriesAndroid?.retire();
      review.syncNext = null;
      review.pending = false;
      block.replaceChildren(node("p","meta",uiText(error) || uiText("Die Runde hat sich geändert. Prüfe den Serienstand erneut.")));
    }
    function matches(row, candidate) {
      return row && row.state === candidate.state && row.expires === candidate.expires &&
        !!row.appPaired === !!candidate.appPaired;
    }
    async function advance(event, candidate) {
      const button = event.currentTarget;
      if (event.detail > 1 || review.pending || readingNextCode() || !live() || invoking || current.busy || !button.isConnected ||
          button !== displayed?.button || !matches(resolve(),candidate)) return;
      const before = current.revision;
      review.pending = true;
      fallback.disabled = button.disabled = true;
      const fresh = await invoke("Refresh");
      if (!live()) return;
      const target = resolve();
      if (!fresh || fresh !== current || fresh.error || fresh.busy || fresh.revision <= before ||
          !matches(target,candidate)) return changed(fresh?.error);
      if (target.state === "paired") {
        const page = navigation, {accountRevision,portal} = fresh.auth;
        closeSeriesReview();
        await network.continueSeries(target,()=>page === navigation && activePage === "network" &&
          !invoking && !current.busy && !current.error && current.auth.portal === portal &&
          seriesSource(source,accountRevision) && matches(resolve(),target));
        return;
      }
      const result = await claimSeries(s,target,fresh.auth.accountRevision,
        row=>live() && row === resolve() && matches(row,candidate));
      if (!live()) return;
      if (!result.cancelled && (!result.paired || result.paired !== resolve())) return changed(result.error);
      review.pending = false;
      sync();
      displayed?.button?.focus();
    }
    function sync() {
      if (review.pending) return;
      const row = resolve();
      clearTimeout(review.expiry);
      const refocus = seriesAndroid?.visible() || displayed?.code === document.activeElement;
      seriesAndroid?.update();
      if (!row || displayed && !matches(row,displayed.row) &&
          !(displayed.row.state === "reserved" && row.state === "paired")) return changed();
      const due = Math.min(Date.parse(row.expires),row.hostState === "waiting" ? Date.parse(row.hostUntil) : Infinity);
      review.expiry = setTimeout(() => {
        if (live() && review.syncNext === sync) sync();
      },Math.min(2147483647,Math.max(0,due-Date.now())));
      const message = view.hostPresence(row);
      if (presence.textContent !== message) presence.textContent = message;
      presence.hidden = !message;
      fallback.disabled = !!current.busy;
      if (!displayed || !matches(row,displayed.row)) {
        // The host can change devices between rounds. Only describe the
        // verified successor, even while the old result is still visible.
        seriesStatus(status,row);
        const intent = seriesStep(row);
        const button = intent ? actionButton(uiText(intent === "claim" ? "Host übernehmen" : "Im Netzwerk öffnen"),
          "btn--primary", e=>advance(e,row),false) : null;
        const code = bngGuest && row.state === "reserved" && seriesAndroid?.offer(row,null,
          ()=>live() && !review.pending && matches(resolve(),row));
        if (code) {
          code.className = "btn btn--secondary";
          code.setAttribute("aria-describedby",description);
        }
        buttons.replaceChildren(button || node("p","meta",uiText("Der Gastgeber muss die Partie noch übernehmen.")),
          ...(code ? [code] : []),fallback);
        displayed = {row,button,code};
        if (refocus) button?.focus();
      }
      if (displayed.button) {
        displayed.button.disabled = !!current.busy;
        displayed.button.setAttribute("aria-describedby",message ? description+" "+presence.id : description);
      }
      if (displayed.code) displayed.code.disabled = !!current.busy || !!seriesAndroid.reading();
    }
    review.changed = changed;
    review.syncNext = sync;
    sync();
  }

  async function reviewSeries(m, stillHere) {
    const {accountRevision,portal} = current.auth, page = navigation;
    if (seriesReview || current.busy || invoking || !seriesSource(m,accountRevision)) return;
    const scope = activePage === "network" && network?.seriesResultScope(m.id);
    const review = {source:() => page === navigation && stillHere() && portal === current.auth.portal &&
      (!scope || scope === network?.seriesResultScope(m.id)) &&
      seriesSource(m,accountRevision)};
    seriesReview = review;
    const live = () => seriesReview === review && seriesDialog.open && !document.hidden && review.source();
    const available = () => !review.pending && !readingNextCode() && !invoking && !current.busy && live();
    const head = node("div","pane__head");
    const title = node("h2","tape",uiText("Serie & Revanche"));
    title.id = "series-title";
    const close = actionButton(uiText("Schließen"), "btn--secondary btn--small", closeSeriesReview, false);
    head.append(title,close);
    const game = node("strong","",m.game), place = node("p","",seekTerms(m));
    game.id = "series-game";
    place.id = "series-place";
    const details = node("div","");
    details.append(game,place,node("p","",m.role === "host" ? uiText("Du bist Gastgeber") : uiText("Du bist Gast")));
    const output = node("div","community-series-out",uiText("Serienstand wird geprüft …"));
    output.setAttribute("role","status");
    seriesDialog.replaceChildren(head,details,output);
    seriesDialog.showModal();
    close.focus();
    let reply;
    try { reply = await bridgeCall("Community",{action:"round-series",id:m.id,mode:m.mode,...(scope ? {accountRevision} : {})}); }
    catch { /* Keep the original card and never substitute another invitation. */ }
    if (!live()) return;
    const data = reply?.data;
    if (reply?.error || data?.id !== m.id || data.action !== "round-series") {
      output.textContent = uiText(reply?.error) || uiText("Das Portal liefert für diese Runde keinen eindeutigen Serienstand.");
      return;
    }
    output.replaceChildren();
    const fallback = window.CommunityUI.renderSeries(m, data, output, available, format => {
      const source = available();
      if (!source || ![1,3].includes(format)) return;
      closeSeriesReview();
      rematch(source,{format,accountRevision,scope});
    }, async resolve => {
      if (!available()) return;
      const fresh = await invoke("Refresh");
      if (!live()) return;
      const row = fresh && fresh === current && !fresh.error && !fresh.busy && resolve(fresh.matches);
      if (!row) {
        output.textContent = uiText("Die Runde hat sich geändert. Prüfe den Serienstand erneut.");
        return;
      }
      show("matches");
      focusMatch(row);
    });
    if (scope) resultNext(review,m,data,fallback,live);
  }

  function rematchButtons(m, stillHere, add) {
    if (m?.state !== "confirmed" || m.tournament) return;
    const ready = event => event.detail <= 1 && event.currentTarget.isConnected && !document.hidden &&
      !invoking && !current.busy && !current.auth.sessionIssue && current.matches?.includes(m) && stillHere();
    if (window.CommunityUI?.roundID(m.id) && ["bng","roper"].includes(m.mode) &&
        ["android","pc","draw"].includes(m.winner) && m.game && m.room &&
        ["FRAG_NET","NETWORKS_333"].includes(m.server) && m.host && m.opponent &&
        m.host.toLowerCase() !== m.opponent.toLowerCase() && seriesSource(m,current.auth.accountRevision)) {
      add("series", uiText("Serie & Revanche"), "btn--small", event => {
        if (ready(event)) reviewSeries(m,stillHere);
      }, !!current.busy);
    }
    if (m.friendly === true) {
      const account = current.auth.accountRevision;
      const eligible = () => window.CommunityUI?.roundID(m.id) && ["bng","roper"].includes(m.mode) &&
        ["FRAG_NET","NETWORKS_333"].includes(m.server) && ["android","pc","draw"].includes(m.winner) &&
        m.game && m.room && m.opponent && m.host && m.host.toLowerCase() !== m.opponent.toLowerCase() &&
        seriesSource(m,account);
      if (!eligible()) return;
      const again = add("friendly", uiText("Neues Freundschaftsspiel"), "btn--secondary", event => {
        if (!ready(event) || !eligible() || creating) return;
        const other = m.role === "host" ? m.opponent : m.host;
        invite(other,m.server,m.room,m.mode,m);
      }, !!current.busy || !!current.auth.sessionIssue);
      const note = uiText("Prüfe zuerst die laufende Serie. Die neue Einladung ist ein eigenes Spiel ohne Wertung.");
      again.setAttribute("aria-description", note);
      return node("p","separate-invite-warning",note);
    }
    const separate = add("invite", uiText("Separate Einladung als Gast"), "btn--secondary", event => {
      if (ready(event)) rematch(m);
    }, !!current.busy || !!current.auth.sessionIssue);
    const warning = uiText("Bei einer separaten Einladung kann das nächste Spiel auch nach einem Freundschaftsspiel für die Rangliste zählen.");
    separate.title = uiText("Diese Einladung ist unabhängig von der bisherigen Serie.") + " " + warning;
    separate.setAttribute("aria-description", warning);
    return node("p", "separate-invite-warning", warning);
  }
  async function rematch(previous, linked) {
    if (invoking || current.busy || !current.auth.signedIn || previous?.state !== "confirmed" ||
        previous.tournament || !current.matches?.includes(previous)) return;
    const scope = linked?.scope;
    if (!scope && activePage !== "matches") show("matches");
    clearRematch();
    const page = navigation, owner = lostInvitations, revision = current.revision;
    const reply = linked ? await invoke("LinkedRematch",previous.id,linked.format,linked.accountRevision) :
      await invoke("Rematch",previous.id);
    if (!reply || uiText(reply.error) || reply !== current || page !== navigation || owner !== lostInvitations ||
        reply.revision <= revision || !reply.auth.signedIn || reply.busy) return;
    const rows = view.rematchCandidates(previous,reply.rematch,reply.matches,reply.auth.player);
    if (!rows.length) return;
    if (scope) {
      if (activePage !== "network" || document.hidden || scope !== network.seriesResultScope(previous.id) ||
          !seriesSource(previous,linked.accountRevision)) return;
      // Only the caller's receipt identifies the requested league rematch.
      // Unverified responses still require manual inspection in Matches.
      if (rows.length === 1 && !reply.rematch.unverified && rows[0].role === "guest" &&
          network.showReturn(previous,rows[0],scope,linked.format)) return;
      show("matches");
    }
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

  // A single timer serves all Android guest cards in the current Home
  // snapshot. Refresh the affected controls without recreating the list.
  const androidCards = new Map();
  let hostTimer;
  function syncHostExpiry() {
    clearTimeout(hostTimer);
    const now = Date.now();
    let due = Infinity;
    for (const [match, sync] of androidCards) {
      sync();
      const end = view.hostDeadline(match);
      if (end > now && view.hostReady(match)) due = Math.min(due, end);
    }
    if (!document.hidden && Number.isFinite(due)) hostTimer = setTimeout(() => {
      syncHostExpiry();
      network?.hostExpiry();
    }, Math.min(due - now, 2147483647));
  }
  document.addEventListener("visibilitychange",syncHostExpiry);

  // A failed refresh can leave the guest without any actions. Keep the
  // explanation on the exact private card, independent of its buttons.
  function guestNotice(match) {
    const {auth,matches} = current;
    if (!match?.reviewNotice || typeof match.reviewNotice !== "string" ||
        !auth.signedIn || auth.sessionIssue || !Number.isSafeInteger(auth.accountRevision) || auth.accountRevision < 1 ||
        !auth.player || match.role !== "guest" || match.opponent !== auth.player || !match.host ||
        match.host.toLowerCase() === auth.player.toLowerCase() || !window.CommunityUI?.roundID(match.id) ||
        !match.game || !match.room || !["FRAG_NET","NETWORKS_333"].includes(match.server) ||
        !["bng","roper"].includes(match.mode) || !matches?.includes(match) ||
        matches.filter(row => row.id === match.id).length !== 1) return null;
    const notice = node("p", "match-review-notice", uiText(match.reviewNotice));
    notice.setAttribute("role","status");
    return notice;
  }

  function matchCard(match, busy, deliveryReports) {
    // Some portal versions keep offering "observe" after a guest has
    // already reported. An outstanding guest decision needs a review,
    // never a new observer for a different game played on the same PC.
    const guestReported = match.mode === "bng" && match.role === "guest" &&
      (match.pcWinner != null || deliveryReports.some(r => r.matchId === match.id &&
        r.guestGame && r.guestGame === match.game));
    const actions = view.matchActions(match).filter(action => action !== "observe" || !guestReported);
    const item = node("li", `match-card${actions.length ? " match-card--action" : ""}`);
    const head = node("div", "match-card__head");
    const title = node("div", "match-card__title");
    title.append(node("h3", "", match.game || uiText("BnG-Begegnung")));
    const badges = node("div", "match-card__badges");
    const state = match.state === "reported" && actions.includes("confirm")
      ? uiText("Bestätigung des Gasts ausstehend") : uiText(match.stateText);
    badges.append(node("span", badgeClass(match.state), state || match.state || uiText("Unbekannt")));
    badges.append(node("span", match.mode === "roper" ? "mode mode--roper" : "mode", view.modeText(match.mode)));
    if (match.friendly === true && !match.tournament)
      badges.append(node("span", "badge badge--live", uiText("Freundschaftsspiel ohne Wertung")));
    if (actions.length) badges.append(node("span", "badge badge--action ic-alert", uiText("Handlungsbedarf")));
    title.append(badges);
    head.append(title, node("span", "badge badge--pc", uiText(match.roleText) || uiText("Unbekannte Rolle")));

    const facts = node("dl", "match-card__facts");
    facts.append(
      fact(uiText("Server"), match.serverText || view.serverText(match.server)),
      fact(uiText("Raum"), match.room),
      fact(uiText("Gast"), match.opponent),
      fact(uiText("Gastgeber"), match.host),
      fact(uiText("Gültig bis"), view.formatTime(match.expires)),
      fact(uiText("App gekoppelt"), match.appPaired ? uiText("Ja") : uiText("Nein"))
    );
    const reports = node("div", "report-grid");
    const hostReport = node("section", "report-card");
    hostReport.append(node("h4", "", uiText("Host-Meldung")), node("p", "", uiText(match.hostReport) || uiText("Noch keine Meldung")));
    const pcReport = node("section", "report-card report-card--pc");
    pcReport.append(node("h4", "", uiText("Gastmeldung")), node("p", "", uiText(match.pcReport) || uiText("Noch keine Meldung")));
    // Go supplies only this account's deliveries. Check the role on this
    // exact card as well, since one player may host and visit different games.
    const self = current.auth.signedIn && current.auth.player?.toLowerCase();
    const host = match.host?.toLowerCase(), guest = match.opponent?.toLowerCase();
    const ownReport = match.role === "host" && self === host ? hostReport :
      match.role === "guest" && self === guest ? pcReport : null;
    if (self && host && guest && host !== guest && ownReport && match.id) {
      const deliveries = deliveryReports.filter(entry => entry.matchId === match.id);
      if (deliveries.length === 1 && !(ownReport === pcReport && deliveries[0].receipt === "host-disputed")) {
        ownReport.append(node("small", "runtime-report", `${uiText("Desktop: ")}${view.reportStatus(deliveries[0])}`));
      }
    }
    reports.append(hostReport, pcReport);
    const comparison = view.compareReports(match);
    const delta = comparison && node("p","report-delta",comparison);
    if (delta) reports.append(delta);
    const review = guestReview(match,reports,delta);

    const hostFacts = node("dl", "host-facts");
    const presence = fact(uiText("Hoststatus"), uiText(match.hostStateText) || uiText("Kein Hoststatus"));
    hostFacts.append(presence);
    if (view.hasHostExpiry(match)) hostFacts.append(fact(uiText("Hoststatus gültig bis"), view.formatTime(match.hostUntil)));

    const buttons = node("div", "actions match-actions");
    if (match.tournament) {
      buttons.append(node("span","tag",uiText("Turnier")));
      const account = current.auth.accountRevision;
      if (currentCupCard(match,account)) buttons.append(actionButton(uiText("Zum Turnier"), "btn--secondary", event => {
        if (event.detail > 1 || invoking || current.busy || !item.isConnected || document.hidden ||
            activePage !== "matches" || !current.matches.includes(match)) return;
        openCupCard(match,account);
      }, busy));
    }
    else if (match.state === "confirmed") {
      const warning = rematchButtons(match,() => activePage === "matches",(_id,...args) => {
        const control = actionButton(...args);
        buttons.append(control);
        return control;
      });
      if (warning) reports.append(warning);
    }
    let enter;
    if (!guestReported && view.canOpenNetwork(match, current.auth.player)) {
      enter = actionButton(uiText("Im Netzwerk öffnen"), "", () => item.isConnected && openNetwork(match), busy);
      buttons.append(enter);
    }
    if (match.appPaired && match.state === "paired" && match.role === "guest") {
      androidCards.set(match, () => {
        if (view.hostReady(match)) return;
        enter?.remove();
        const text = view.hostDeadline(match) <= Date.now() && (!match.hostState || match.hostState === "waiting") ?
          uiText("Abgelaufen") : match.hostState === "playing" ? uiText("Spiel läuft") :
          match.hostState === "closed" ? uiText("Beendet") : uiText("Hoststatus unbekannt");
        presence.lastElementChild.textContent = text;
      });
    }
    for (const action of actions) {
      if (action === "claim-host") {
        buttons.append(actionButton(uiText("Host übernehmen"), "", event => {
          const available = () => item.isConnected && activePage === "matches" && !invoking && !current.busy &&
            current.auth.signedIn && !current.auth.sessionIssue && current.auth.player === match.host &&
            match.role === "host" && match.state === "reserved" && current.matches.includes(match) &&
            current.matches.filter(row => row.id === match.id).length === 1;
          if (event.detail > 1 || !available() ||
              !window.confirm(uiText("Möchtest du diesen reservierten Host wirklich für deinen PC übernehmen?")) || !available()) return;
          const focus = afterReservation({...match, name:match.opponent, claim:match});
          invoke("ClaimHost", match.id).then(focus);
        }, busy));
      } else if (action === "observe") {
        buttons.append(actionButton(uiText("Diese Runde beobachten"), "", event => {
          if (event.detail <= 1 && item.isConnected && activePage === "matches" && current.matches.includes(match))
            invoke("StartObservation", match.id);
        }, busy));
      } else if (action === "host-presence") {
        buttons.append(actionButton(uiText("Host wartet jetzt im Spiel"), "", () => {
          if (window.confirm(uiText("Bist du jetzt als dieser PC-Host im Spiel und wartest auf den Gast?"))) invoke("ConfirmHostWaiting", match.id);
        }, busy));
      } else if (action === "cancel" && match.state === "paired") {
        buttons.append(actionButton(uiText("Abbruch prüfen"), "btn--secondary", event => {
          if (item.isConnected && event.detail <= 1) checkInterruption(match);
        }, busy || !pairedDecision(match)()));
      } else {
        const account = current.auth.accountRevision;
        if (action === "cancel" && (match.state !== "reserved" || match.role !== "guest" || !account)) continue;
        const shown = action === "cancel" ? null : shownReview(match,account);
        const report = action === "confirm" && view.confirmationReport(match, current.auth.player);
        const control = actionButton(decisionLabels[action], action === "cancel" ? "btn--danger" : "", event => {
          const available = () => !invoking && !current.busy && item.isConnected && activePage === "matches" &&
            current.auth.signedIn && !current.auth.sessionIssue && current.matches.includes(match) &&
            account && account === current.auth.accountRevision && (shown || match.state === "reserved") &&
            current.matches.filter(row => row.id === match.id).length === 1;
          if (event.detail > 1 || !available()) return;
          const local = report ? review?.read() : null;
          if (local === false) return;
          const question = report ? [view.compareReports(match,local),local?.lines.join("\n"),report,decisionQuestions[action]].filter(Boolean).join("\n\n") : decisionQuestions[action];
          if (window.confirm(question) && available() && (!report || review?.read() === local)) {
            if (shown) invoke("ReviewGuest", match.id, action, shown);
            else invoke("Decision", match.id, "cancel", "reserved", account);
          }
        }, busy || (action === "confirm" && !report));
        if (review && action === "confirm") review.confirm = control;
        buttons.append(control);
      }
    }
    buttons.append(actionButton(uiText("Details & Meldung"), "btn--secondary", () => {show("community");community.match(match.id);}, busy));
    buttons.append(actionButton(uiText("Im Browser öffnen"), "btn--secondary", () => invoke("OpenMatch", match.id), busy));
    item.append(head, facts, reports, hostFacts);
    const notice = guestNotice(match);
    if (notice) item.append(notice);
    item.append(buttons);
    return item;
  }

  const seekDialog = byId("seek-review");
  const seekFormat = bestOf => bestOf === 1 ? uiText("Einzelpartie") : bestOf === 3 ? uiText("Best-of-3 · zwei Siege") : "";
  const seekTerms = seek => [view.modeText(seek.mode),view.serverText(seek.server),seek.room].join(" · ");
  let seekChoice = null;

  // A Home refresh can reorder the list. Only the same player's unique
  // offer, renewal, format and login may keep a pending confirmation.
  function sameSeek({seek, host, portal, revision, lobby}) {
    const a = current.auth;
    if (current.busy || !a.signedIn || a.sessionIssue || a.player !== host || a.portal !== portal ||
        a.accountRevision !== revision || !Array.isArray(current.seeking) || (lobby && !lobby.current())) return false;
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
      if (choice.lobby) return choice.lobby.restore();
      const rows = view.publicSeeking(current.seeking, choice.host);
      const index = rows.findIndex(s => s.player === choice.seek.player);
      ui.seekingList.children[index]?.querySelector("button")?.focus();
    }
  }
  seekDialog.oncancel = event => { event.preventDefault(); closeSeek(true); };
  seekDialog.onclose = () => { if (!seekDialog.open) closeSeek(); };
  document.addEventListener("visibilitychange", () => { if (document.hidden) closeSeek(); });

  // Network snapshots can invalidate a seat without a new portal snapshot.
  function checkLobbySeek() {
    if (!seekChoice?.lobby || sameSeek(seekChoice)) return false;
    closeSeek();
    return true;
  }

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
      !invoking && activePage === (choice.lobby ? "network" : "matches") && !document.hidden && sameSeek(choice);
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
        if (sameSeek(choice)) {
          const finish = choice.lobby?.finish || afterReservation({...seek, role:"host"});
          invoke("AcceptSeek", host, expected, legacy).then(finish);
        }
      });
      commit.setAttribute("aria-describedby", "seek-place seek-roles seek-length seek-condition");
      actions.append(cancel, commit);
    }
    seekDialog.append(actions);
    if (!seekDialog.open) seekDialog.showModal();
    title.focus();
  }

  function seekOffer(seek, host) {
    const choice = {seek:{...seek}, host, portal:current.auth.portal, revision:current.auth.accountRevision, bestOf:seek.bestOf};
    const known = seekFormat(seek.bestOf);
    const invalid = !known && seek.bestOf !== undefined;
    const allowed = !invalid && [true,false,undefined].includes(seek.checked) &&
      Number.isSafeInteger(seek.player) && seek.player > 0 && seek.name.trim() &&
      Number.isSafeInteger(seek.renewed) && seek.renewed > 0 && typeof seek.room === "string" && seek.room.trim() &&
      ["bng","roper"].includes(seek.mode) && ["FRAG_NET","NETWORKS_333"].includes(seek.server) &&
      (!seek.checked || (Number.isSafeInteger(choice.revision) && choice.revision > 0 &&
        (seek.accountRevision === undefined || seek.accountRevision === choice.revision))) && sameSeek(choice);
    return {choice, known, invalid, allowed};
  }

  // Only a checked request at this exact location can be accepted from
  // the player list. Other requests remain on the full search page.
  function lobbySeek(name, server, room) {
    const host = current.auth.player;
    const seek = view.publicSeeking(current.seeking, host).find(row => row.name.toLowerCase() === name.toLowerCase());
    if (seek?.checked !== true || seek.server !== server || seek.room !== room) return;
    const {choice, known, allowed} = seekOffer(seek, host);
    if (!allowed) return;
    return {
      key:[seek.player,seek.name,seek.mode,seek.server,seek.room,seek.renewed,seek.bestOf,seek.accountRevision],
      terms:view.modeText(seek.mode) + " · " + (known || uiText("Partielänge vor der Zusage wählen")),
      open(lobby) {
        const next = {...choice,lobby};
        if (activePage !== "network" || invoking || seekChoice || document.hidden || !sameSeek(next)) return;
        seekChoice = next;
        reviewSeek(next);
      }
    };
  }

  function seekCard(seek, busy, host) {
    const item = node("li", "lobby-card");
    const body = node("div", "lobby-card__body");
    const {choice, known, invalid, allowed} = seekOffer(seek, host);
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

  const seekChanged = "Deine Suche hat sich geändert. Prüfe den aktuellen Stand.";
  const seekUnconfirmed = "Die Änderung ist nicht bestätigt. Aktualisiere deine Suche, bevor du es erneut versuchst.";
  let own = {};
  const seekDescription = s => seekTerms(s) + " · " + (seekFormat(s.bestOf) || uiText("Partielänge unbekannt"));
  const seekFields = () => ({mode:ui.seekMode.value, server:ui.seekServer.value,
    room:ui.seekRoom.value, bestOf:Number(ui.seekFormat.value)});
  const sameTerms = (a,b) => ["mode","server","room","bestOf"].every(k => a[k] === b[k]);

  function adoptSeek(s) {
    ui.seekMode.value = s?.mode || "bng";
    ui.seekServer.value = s?.server || "FRAG_NET";
    ui.seekRoom.value = s?.room || "";
    // A legacy search with no length requires an explicit selection.
    ui.seekFormat.value = s ? String(s.bestOf ?? "") : "1";
    own.dirty = own.conflict = false;
  }
  function ownControls() {
    const {auth,busy} = current;
    const locked = busy || !!own.pending || !auth.signedIn || !!auth.sessionIssue;
    const refresh = !!(own.invalid || own.uncertain || own.stale);
    const unavailable = locked || refresh;
    const blocked = unavailable || own.conflict || !Number.isSafeInteger(auth.accountRevision) || auth.accountRevision < 1;
    for (const field of [ui.seekMode,ui.seekServer,ui.seekRoom,ui.seekFormat]) field.disabled = !!unavailable;
    ui.seekButton.disabled = !!blocked || !seekFormat(Number(ui.seekFormat.value));
    ui.stopSeekButton.hidden = !current.ownSeek || !!own.invalid;
    ui.stopSeekButton.disabled = !!blocked || ui.stopSeekButton.hidden;
    const reason = own.uncertain ? seekUnconfirmed : seekChanged;
    ui.seekNotice.hidden = !refresh && !own.conflict && (!own.changed || current.error === reason);
    ui.seekNotice.querySelector("p").textContent = uiText(reason);
    ui.seekNotice.querySelector("p").hidden = current.error === reason;
    byId("own-seek-reload").hidden = !refresh;
    byId("own-seek-reload").disabled = locked;
    for (const id of ["own-seek-reset","own-seek-keep"]) {
      byId(id).hidden = refresh || !own.conflict;
      byId(id).disabled = !!unavailable;
    }
    ui.seekLobby.hidden = !own.lobby || !!blocked;
    ui.seekLobby.querySelector("p").textContent = own.lobby ?
      view.serverText(own.lobby.server) + " · " + own.lobby.room : "";
  }

  function renderOwnSeek(s, reset) {
    if (reset) { own = {}; adoptSeek(null); }
    const {auth,ownSeekRevision} = current;
    // A portal that has supplied a revision cannot silently switch back to
    // unguarded writes in this session. Even an empty listing has a revision.
    own.versioned ||= ownSeekRevision !== undefined;
    const invalidRevision = own.versioned && (typeof ownSeekRevision !== "string" || !/^[0-9a-f]{32}$/.test(ownSeekRevision));
    // Home binds ownSeek to the signed-in account. The portal can omit name and ID.
    own.invalid = invalidRevision || s && (!auth.signedIn ||
      (s.name !== undefined && s.name !== "" && (typeof s.name !== "string" || s.name.toLowerCase() !== auth.player?.toLowerCase())) ||
      (s.player !== undefined && (!Number.isSafeInteger(s.player) || s.player < 0)) ||
      !Number.isSafeInteger(s.renewed) || s.renewed < 1 ||
      !["bng","roper"].includes(s.mode) || !["NETWORKS_333","FRAG_NET"].includes(s.server) ||
      typeof s.room !== "string" || !s.room.trim() || (s.bestOf !== undefined && !seekFormat(s.bestOf)) ||
      (s.accountRevision !== undefined && s.accountRevision !== auth.accountRevision));
    const active = !!s && !own.invalid;
    const previous = own.last?.previous;
    if (own.invalid) {
      own.last = own.lobby = null;
      if (!own.dirty) adoptSeek(null);
    } else if (!own.last || ownSeekRevision !== own.last.ownSeekRevision || !!s !== !!previous ||
      s && ["player","name","mode","server","room","bestOf","checked","renewed","accountRevision"]
        .some(k => s[k] !== previous[k])) {
      // Identical terms can belong to a later listing. Retire the old
      // selection and wait for the result of our own write before adopting it.
      if (own.dirty || own.pending || (activePage === "matches" && own.last?.ownSeekRevision !== undefined)) own.conflict = true;
      else adoptSeek(s);
      own.changed = !reset && !!own.last;
      own.last = {previous:s ? {...s} : null};
      if (own.versioned) own.last.ownSeekRevision = ownSeekRevision;
      own.lobby = null;
    }
    ui.ownSeekBadge.className = active ? "badge badge--live" : "badge badge--stale";
    ui.ownSeekBadge.textContent = active ? uiText("Suche aktiv") : own.invalid ? uiText("Unbekannt") : uiText("Nicht aktiv");
    ui.ownSeekSummary.textContent = active ? seekDescription(s) + uiText(" · erneuert ") + view.formatRenewed(s.renewed) :
      own.invalid ? "" : uiText("Du suchst aktuell nicht öffentlich nach einem Spiel.");
    ownControls();
  }

  // The room dialog edits a private draft. The account, previous listing,
  // recovery after a lost response and write itself belong to the same
  // controller as the full search form under Matches.
  const roomDialog = byId("net-own-dialog");
  let roomChoice;
  function roomSearchTarget() {
    if (activePage !== "network" || document.hidden || current.busy || !own.last ||
        own.pending || own.dirty || own.invalid || own.conflict || own.stale || own.uncertain) return;
    const place = network?.ownSearchRoom();
    const previous = own.last.previous;
    if (place && place.account === current.auth.accountRevision &&
        (!previous || previous.room === place.room && previous.server === place.server)) return place;
  }
  function closeRoomSearch() {
    if (!roomChoice) return;
    roomChoice = null;
    if (roomDialog.open) roomDialog.close();
    roomDialog.replaceChildren();
  }
  function roomSearchCurrent(choice) {
    return choice === roomChoice && roomDialog.open && choice.last === own.last &&
      choice.place.key === roomSearchTarget()?.key && choice.page === navigation;
  }
  function syncRoomSearch() {
    if (roomChoice && !roomSearchCurrent(roomChoice)) closeRoomSearch();
    const direct = roomSearchTarget();
    const active = current.auth.signedIn && !current.auth.sessionIssue && !own.invalid &&
      !own.stale && !own.uncertain && current.ownSeek;
    const status = byId("net-own-status"), summary = byId("net-own-summary");
    status.hidden = !active;
    const terms = active ? seekDescription(active) : "";
    if (summary.textContent !== terms) summary.textContent = terms;
    const feedback = byId("net-own-feedback");
    const problem = own.uncertain ? seekUnconfirmed : own.stale || own.invalid ? seekChanged : "";
    const text = current.auth.signedIn && !current.auth.sessionIssue ? uiText(problem) : "";
    if (feedback.textContent !== text) feedback.textContent = text;
    feedback.hidden = !text;
    const reload = byId("net-own-reload");
    reload.hidden = !text;
    reload.disabled = !!own.pending || !!current.busy;
    byId("net-own-notice").hidden = !active && !text;
    for (const b of [byId("net-search"),status]) {
      b.disabled = !!own.pending || !!current.busy;
      if (direct) {
        b.setAttribute("aria-haspopup","dialog");
        b.setAttribute("aria-controls",roomDialog.id);
      } else {
        b.removeAttribute("aria-haspopup");
        b.removeAttribute("aria-controls");
      }
    }
  }
  function openRoomSearch(place) {
    if (invoking || roomChoice || document.querySelector("dialog[open]")) return;
    const last = own.last, previous = last.previous;
    const header = node("div","pane__head"), title = node("h2","tape",uiText("Eigene Suche"));
    title.id = "net-own-title";
    const cancel = actionButton(uiText("Schließen"),"btn--secondary btn--small",closeRoomSearch);
    cancel.id = "net-own-close";
    header.append(title,cancel);
    const location = node("p","",view.serverText(place.server) + " · " + place.room);
    location.id = "net-own-place";
    const help = node("p","",uiText("Deine Suche ist im Portal öffentlich sichtbar.") + " " +
      uiText("Du suchst als Gast und bestätigst das Ergebnis. Wer annimmt, ist Gastgeber und meldet es."));
    help.id = "net-own-help";
    roomDialog.replaceChildren(header,location,help);
    if (previous) {
      const terms = node("p","",ui.ownSeekSummary.textContent);
      terms.id = "net-own-previous";
      roomDialog.append(terms);
    }
    function field(original,id,value) {
      const box = node("div","field"), select = original.cloneNode(true);
      select.id = "net-own-" + id;
      select.removeAttribute("aria-describedby");
      select.disabled = false;
      select.value = value;
      const label = node("label","",select.getAttribute("aria-label") || original.labels[0].textContent);
      label.htmlFor = select.id;
      box.append(label,select);
      roomDialog.append(box);
      return select;
    }
    const mode = field(ui.seekMode,"mode",previous?.mode || "bng");
    const format = field(ui.seekFormat,"format",previous ? String(previous.bestOf ?? "") : "1");
    const choice = roomChoice = {place,last,page:navigation,fields:()=>({
      server:place.server,room:place.room,mode:mode.value,bestOf:Number(format.value)
    })};
    const submit = stop => event => {
      if (event.detail > 1 || !event.currentTarget.isConnected || !roomSearchCurrent(choice)) return;
      sendOwnSeek(stop,choice);
    };
    const actions = node("div","series-actions");
    const start = actionButton(uiText("Suche starten / erneuern"),"btn--primary",submit(false));
    start.id = "net-own-start";
    const stop = actionButton(uiText("Suche beenden"),"btn--secondary",submit(true));
    stop.id = "net-own-stop";
    stop.hidden = !previous;
    format.onchange = () => { start.disabled = !seekFormat(Number(format.value)); };
    format.onchange();
    actions.append(start,stop);
    const more = node("button","net-link",uiText("Öffentliche Suchen"));
    more.type = "button";
    more.id = "net-own-list";
    more.onclick = () => {
      if (!roomSearchCurrent(choice)) return;
      show("matches");
      byId("public-title").focus();
      ui.publicPanel.scrollIntoView({block:"start"});
    };
    roomDialog.append(actions,more);
    roomDialog.showModal();
    mode.focus();
  }
  roomDialog.oncancel = e => { e.preventDefault(); closeRoomSearch(); };
  roomDialog.onclose = () => { if (!roomDialog.open) closeRoomSearch(); };
  byId("net-own-status").onclick = e => {
    if (!e.currentTarget.hidden && e.detail <= 1) byId("net-search").click();
  };
  document.addEventListener("visibilitychange",syncRoomSearch);
  function search(server, room) {
    if (!current.auth.signedIn) return show("account");
    const place = roomSearchTarget();
    if (place) return openRoomSearch(place);
    show("matches");
    if (!room || !["FRAG_NET","NETWORKS_333"].includes(server) ||
        own.pending || own.invalid || own.uncertain || own.stale || current.auth.sessionIssue) return;
    if (!current.ownSeek && !own.dirty) {
      ui.seekRoom.value = room;
      ui.seekServer.value = server;
      own.dirty = true;
    } else if (ui.seekRoom.value !== room || ui.seekServer.value !== server) {
      own.lobby = {room,server};
    }
    ownControls();
    ui.seekPanel.scrollIntoView({block:"nearest"});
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
    ui.observationReport.textContent = observation.report ? view.reportStatus(observation.report) : "";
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
      friendlyDraft = null;
      ui.createForm.reset();
      lostInvitations = new Map();
      clearRematch();
    }
    current = snapshot;
    openSeries.check();
    checkSeriesReview();
    if (seekChoice && !seekChoice.lobby && !sameSeek(seekChoice)) {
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
    // The same receipt warning can arrive in both fields. Do not echo
    // a private card's notice at the top of every portal page.
    const cardError = snapshot.error && matches.some(m => m.reviewNotice === snapshot.error);
    ui.error.hidden = !snapshot.error || !!cardError;
    ui.errorText.textContent = cardError ? "" : uiText(snapshot.error) || "";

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
    renderOwnSeek(snapshot.ownSeek, accountChanged || !signedIn);

    ui.signedOut.hidden = signedIn;
    byId("matches-refresh").textContent = signedIn ? uiText("Aktualisieren") : uiText("Zum Konto");
    byId("matches-refresh").disabled = !!snapshot.busy;
    ui.empty.hidden = !signedIn || snapshot.busy || !!snapshot.error || matches.length !== 0;
    ui.unavailable.hidden = !signedIn || snapshot.busy || !snapshot.error || matches.length !== 0;
    network?.update(snapshot);
    androidCards.clear();
    ui.list.replaceChildren(...matches.map((match) => matchCard(match, snapshot.busy, Array.isArray(snapshot.reports) ? snapshot.reports : [])));
    syncHostExpiry();
    ui.list.hidden = matches.length === 0;
    if (focused && signedIn) {
      const same = matches.filter(m => m.id === focused.id && m.game === focused.game);
      if (same.length === 1) focusMatch(same[0]);
    }
    ui.seekingEmpty.hidden = !signedIn || seeking.length !== 0;
    ui.seekingList.replaceChildren(...seeking.map((seek) => seekCard(seek, snapshot.busy, snapshot.auth.player)));
    ui.hostsEmpty.hidden = !signedIn || hosts.length !== 0;
    ui.hostList.replaceChildren(...hosts.map(hostCard));
    community?.update?.(snapshot);
    syncGuestReviews();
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
    const invitation = method === "CreateMatch" || method === "CreateBestOfThree" || method === "CreateFriendly";
    const login = ["Refresh","AcceptSeek","ClaimHost","ClaimSeriesHost","StartSeek","StopSeek","LinkedRematch","Decision","ReviewGuest"].includes(method) || invitation ? current.auth : null;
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
  async function refreshMatches() {
    const state = own;
    const reply = await invoke("Refresh");
    if (state === own && reply === current && reply?.auth?.signedIn && !reply.auth.sessionIssue && !reply.busy && !reply.error) {
      // A snapshot can reflect the room write before its desktop reply is
      // lost. Only reconcile that dialog's state, never an edited form.
      if (own.roomRecovery && !own.invalid && !own.dirty && !own.pending) {
        adoptSeek(current.ownSeek);
        own.changed = false;
      }
      own.roomRecovery = false;
      own.uncertain = own.stale = false;
      ownControls();
      syncRoomSearch();
    }
  }
  ui.refreshButton.addEventListener("click", refreshMatches);
  byId("matches-refresh").onclick=()=>current.auth.signedIn?refreshMatches():show("account");
  byId("own-seek-reload").onclick=refreshMatches;
  byId("net-own-reload").onclick = event => {
    if (event.detail > 1 || event.currentTarget.hidden || activePage !== "network" ||
        document.hidden || invoking || current.busy || own.pending) return;
    refreshMatches();
  };
  ui.createForm.addEventListener("input", renderCreation);
  ui.createForm.addEventListener("change", renderCreation);
  ui.createButton.addEventListener("pointerdown", () => {
    const a = creation();
    invitationPress = {owner:lostInvitations,draft:friendlyDraft,key:a.key,bestOf:a.bestOf,friendly:a.friendly,type:a.type,id:a.match?.id};
  });
  ui.createButton.addEventListener("click", event => {
    const before = invitationPress, a = creation();
    invitationPress = null;
    if (event.detail > 1 || (event.detail && before && (before.owner !== lostInvitations || before.draft !== friendlyDraft ||
        before.key !== a.key || before.bestOf !== a.bestOf || before.friendly !== a.friendly || before.type !== a.type || before.id !== a.match?.id))) event.preventDefault();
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
        const lost = {known:new Set((current.matches || []).map(m => m.id)),waiting:true,bestOf:a.bestOf,friendly:a.friendly};
        if (a.type === "send") owner.set(a.key,lost);
        const [name,mode,server,room] = a.args;
        const focus = afterReservation({name,mode,server,room,role:"guest"});
        const reply = a.friendly ? await invoke("CreateFriendly", ...a.args, a.bestOf, current.auth.accountRevision)
          : a.bestOf === 3 ? await invoke("CreateBestOfThree", ...a.args, current.auth.accountRevision)
          : await invoke("CreateMatch", ...a.args);
        if (owner !== lostInvitations) return;
        // A regular reservation with the same players is not proof of an
        // unrated game. Only the controller's checked receipt can focus it.
        if (creation().key === a.key && (!a.friendly || reply?.invitations?.some(e =>
            e.friendly === true && e.bestOf === a.bestOf && e.state === "found" &&
            e.matchId === reply.focusMatchId && invitationKey(e.opponent,e.mode,e.server,e.room) === a.key))) focus(reply);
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
  function editSeek() {
    own.dirty = true;
    own.changed = false;
    ownControls();
  }
  ui.seekForm.addEventListener("input",editSeek);
  ui.seekForm.addEventListener("change",editSeek);
  byId("own-seek-prefill").onclick = () => {
    if (!own.lobby || ui.seekLobby.hidden) return;
    ui.seekRoom.value = own.lobby.room;
    ui.seekServer.value = own.lobby.server;
    own.lobby = null;
    editSeek();
  };
  byId("own-seek-reset").onclick = () => {
    if (!own.conflict || byId("own-seek-reset").hidden) return;
    adoptSeek(current.ownSeek);
    own.changed = false;
    ownControls();
  };
  byId("own-seek-keep").onclick = () => {
    if (!own.conflict || byId("own-seek-keep").hidden) return;
    own.conflict = false;
    editSeek();
  };
  async function sendOwnSeek(stop, choice) {
    const state = own, page = navigation, last = own.last;
    const {accountRevision} = current.auth;
    const read = choice ? choice.fields : seekFields;
    const valid = () => last && state === own && page === navigation && !document.hidden &&
      !invoking && !current.busy && !own.pending && last === own.last &&
      (choice ? roomSearchCurrent(choice) : activePage === "matches" && !(stop ? ui.stopSeekButton : ui.seekButton).disabled);
    if (!valid()) return;
    const fields = read(), {previous} = last;
    if (stop ? !previous : !fields.room.trim() || !["bng","roper"].includes(fields.mode) || !seekFormat(fields.bestOf)) return;
    if (!stop && previous && !sameTerms(previous, fields)) {
      const question = uiText("Aktive Suche ändern?") + "\n\n" + uiText("Bisher · ") + seekDescription(previous) +
        "\n" + uiText("Neu · ") + seekDescription(fields);
      if (!window.confirm(question) || !valid() || !sameTerms(fields,read())) return;
    }
    if (choice) closeRoomSearch();
    own.pending = true;
    own.changed = false;
    own.lobby = null;
    ownControls();
    syncRoomSearch();
    const reply = stop ? await invoke("StopSeek", {accountRevision,...last}) :
      await invoke("StartSeek", {...fields,accountRevision,...last});
    if (state !== own) return;
    own.pending = false;
    own.uncertain = !reply?.auth || reply.error === seekUnconfirmed;
    own.roomRecovery = !!choice && own.uncertain;
    if (reply?.error === seekChanged) {
      // A rejected write can also lose its follow-up Home request. Do
      // not present the rejected revision as the current listing.
      own.stale = own.versioned && last === own.last;
      own.conflict = true;
    } else if (!own.uncertain && !reply.error && !reply.busy && !own.invalid && reply === current) {
      adoptSeek(current.ownSeek);
      own.changed = false;
    }
    ownControls();
    syncRoomSearch();
  }
  for (const button of [ui.seekButton,ui.stopSeekButton,byId("own-seek-keep"),byId("own-seek-reset")]) {
    let pressed;
    button.addEventListener("pointerdown", () => { pressed = {state:own,last:own.last}; });
    button.addEventListener("click", event => {
      const stale = event.detail && pressed && (pressed.state !== own || pressed.last !== own.last);
      pressed = null;
      if (stale || event.detail > 1) {
        event.preventDefault();
        event.stopImmediatePropagation();
      } else if (button === ui.stopSeekButton) sendOwnSeek(true);
    }, true);
  }
  ui.seekForm.addEventListener("keydown", e => { if (e.key === "Enter" && e.repeat) e.preventDefault(); });
  ui.seekForm.addEventListener("submit", event => { event.preventDefault(); sendOwnSeek(false); });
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
      navigation:()=>navigation,
      invoke,bridgeCall,show,invite,rematchButtons,checkSeriesReview,checkOpenSeries:openSeries.check,search,scheduleHome,reviewLobbyMatch,reviewResult,syncGuestReviews,guestNotice,
      lobbySeek,checkLobbySeek,syncRoomSearch,syncCupRoom:()=>community?.syncCupRoom?.(),
      backToCommunity(target){
        if(activePage!=="network"||invoking||current.busy||target.account!==current.auth.accountRevision||
          current.auth.sessionIssue||(target.preview?target.portal!==current.auth.portal:!current.auth.signedIn))return;
        show("community");
        if(target.preview)community.returnToChat(target);
        else community.fromRoom(target.id,target.page);
        return true;
      },
      organize(room,currentRoom){
        if(invoking||current.busy||activePage!=="network"||!currentRoom())return;
        show("community");
        const page=navigation;
        community.organize(room,()=>navigation===page&&currentRoom());
      },
      match(id){show("community");community.match(id);},
      tournament(match,account,currentResult){
        show("community");
        const page=navigation;
        community.tournament(match,account,()=>navigation===page&&currentResult());
      },
      duelProfile(name,mode,currentResult,id){
        if(invoking||current.busy||activePage!=="network"||!currentResult())return;
        show("community");
        const page=navigation;
        community.duelProfile(name,mode,()=>navigation===page&&!document.hidden&&currentResult(),id);
      },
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
