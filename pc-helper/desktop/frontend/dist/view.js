(function (root, factory) {
  'use strict';
  const api = factory();
  if (typeof module === "object" && module.exports) module.exports = api;
  root.BngClientView = api;
})(typeof globalThis !== "undefined" ? globalThis : this, function () {
  "use strict";
  const uiText = globalThis.BngLocale?.text || (value => value);

  const implementedMatchActions = ["claim-host", "observe", "host-presence", "confirm", "dispute", "cancel"];

  // The server is authoritative. Unknown and future runtime actions are not
  // rendered as dead buttons, even if an older adapter happened to pass them.
  function matchActions(match) {
    const offered = match && Array.isArray(match.actions) ? match.actions : [];
    return implementedMatchActions.filter((action) => offered.includes(action));
  }

  // Details, Home and the lobby must agree on the current player's role.
  function hasNetworkRole(match, player) {
    if (!player || !match?.id || match.state !== "paired" || match.hostState === "closed") return false;
    const host = match.role === "host";
    if ((!host && match.role !== "guest") || (host ? match.host : match.opponent) !== player) return false;
    if (match.appPaired && (host || match.mode !== "bng")) return false;
    const actions = matchActions(match);
    return match.mode === "bng" ? actions.includes("observe") :
      match.mode === "roper" && actions.includes(host ? "host-presence" : "cancel");
  }

  function hostDeadline(m) {
    const end = m.appPaired && m.expires ? Date.parse(m.expires) : Infinity;
    return m.hostState === "waiting" ? Math.min(Date.parse(m.hostUntil),end) : end;
  }

  // A legacy app may supply no presence at all. Once an Android
  // host publishes a lease, a new guest may enter only while it waits.
  function hostReady(m, includeExpired = false) {
    const due = hostDeadline(m);
    if (!m.hostState && !m.hostUntil) return due > Date.now();
    if (m.hostState !== "waiting" || !hasHostExpiry(m)) return false;
    return Number.isFinite(due) && (includeExpired || due > Date.now());
  }

  function canOpenNetwork(match, player) {
    return hasNetworkRole(match, player) && (!match.appPaired || hostReady(match));
  }

  function hasHostExpiry(match) {
    return !!(match && typeof match.hostUntil === "string" && match.hostUntil.length > 0);
  }

  function hostPresence(m) {
    if (m.state !== "paired") return "";
    if (m.tournament && !(m.mode === "bng" && m.appPaired && m.role === "guest")) return "";
    if (!m.hostState) return m.appPaired && hostDeadline(m) <= Date.now() ?
      uiText("Hoststatus")+" · "+uiText("Abgelaufen") : "";
    let label;
    if (m.hostState === "waiting") {
      const until = hostDeadline(m);
      if (!Number.isFinite(until)) return uiText("Hoststatus unbekannt");
      label = until <= Date.now() ? uiText("Abgelaufen") :
        uiText("Wartet im Spiel")+" · "+uiText("Gültig bis")+" "+formatTime(new Date(until).toISOString());
    } else if (m.hostState === "playing") label = uiText("Spiel läuft");
    else if (m.hostState === "closed") label = uiText("Beendet");
    else return uiText("Hoststatus unbekannt");
    return uiText("Hoststatus")+" · "+label;
  }

  // Only the explicit command result may nominate cards. Never infer a
  // rematch from a newer Home snapshot, the list order or a lobby alias.
  function rematchCandidates(previous, result, matches, player) {
    const ids = result?.matchIds;
    if (!player || !previous?.id || previous.state !== "confirmed" || previous.tournament ||
        result?.previousId !== previous.id || !Array.isArray(matches) || !Array.isArray(ids) ||
        !ids.length || ids.length > matches.length || new Set(ids).size !== ids.length) return [];
    function peer(m) {
      if (m.role === "host" && m.host === player) return m.opponent;
      if (m.role === "guest" && m.opponent === player) return m.host;
    }
    const other = peer(previous);
    if (!other || other === player) return [];
    const cards = [];
    for (const id of ids) {
      const rows = matches.filter(m => m.id === id);
      const m = rows[0];
      if (!id || id === previous.id || rows.length !== 1 || !m.game || m.tournament ||
          !["reserved","paired","reported"].includes(m.state) || peer(m) !== other ||
          m.mode !== previous.mode || m.server !== previous.server || m.room !== previous.room) return [];
      cards.push(m);
    }
    return cards;
  }

  // A series ID denotes the first game. The current game can be the only
  // one still in Home, especially after a restart on a different device.
  function openSeriesCard(snapshot, series, expected) {
    const {matches,auth} = snapshot;
    if (!auth?.signedIn || auth.sessionIssue || !auth.player || !Array.isArray(matches) ||
        !series?.matchId || !["bng","roper"].includes(series.mode)) return null;
    const rows = matches.filter(m => m?.id === series.matchId);
    const m = rows.length === 1 && rows[0];
    const cup = series.kind === "cup";
    if (!m || (cup ? m.tournament !== true : !!m.tournament) || m.mode !== series.mode ||
        ![m.game,m.room,m.host,m.opponent].every(v => typeof v === "string" && v.trim()) ||
        !["FRAG_NET","NETWORKS_333"].includes(m.server) || !["reserved","paired","reported"].includes(m.state) ||
        m.host.toLowerCase() === m.opponent.toLowerCase() ||
        !(m.role === "host" && m.host === auth.player || m.role === "guest" && m.opponent === auth.player)) return null;
    if (cup && series.id !== series.matchId) {
      const first = matches.filter(row => row?.id === series.id);
      if (first.length > 1 || first.length && (first[0].tournament !== true || !first[0].game ||
          !["confirmed","cancelled","expired"].includes(first[0].state) ||
          ["mode","role","host","opponent","room","server"].some(key => first[0][key] !== m[key]))) return null;
    }
    if (expected && ["id","game","mode","role","host","opponent","room","server"].some(k => m[k] !== expected[k]))
      return null;
    return m;
  }

  function publicSeeking(seeking, player) {
    if (!Array.isArray(seeking)) return [];
    const ownName = typeof player === "string" ? player.toLowerCase() : "";
    return seeking.filter((seek) => seek && typeof seek.name === "string" && seek.name.toLowerCase() !== ownName);
  }

  function formatTime(value) {
    if (!value) return "—";
    const parsed = new Date(value);
    return Number.isNaN(parsed.getTime()) ? String(value) : parsed.toLocaleString((globalThis.BngLocale?.locale || "de-DE"));
  }

  function formatRenewed(milliseconds) {
    return Number.isFinite(milliseconds) && milliseconds > 0 ? formatTime(new Date(milliseconds)) : "—";
  }

  function modeText(mode) {
    return mode === "roper" ? "Roper" : "BnG";
  }

  function serverText(server) {
    if (server === "FRAG_NET") return "Frag-Net";
    if (server === "NETWORKS_333") return "333networks";
    return server || "—";
  }

  // The two game processes stop their clocks independently. Keep both
  // readings intact. Each mode checks the provenance of the two times.
  function smallClockDelta(a, b) {
    return [a,b].every(n=>Number.isSafeInteger(n) && n>=0 && n<=86400) &&
      a !== b && Math.abs(a - b) <= 5;
  }

  function minorClockDifference(m) {
    return m?.mode === "bng" && !m.tournament && (!m.appPaired || m.role === "guest") &&
      ["pc","android","draw"].includes(m.winner) && m.winner === m.pcWinner &&
      smallClockDelta(m.seconds,m.pcSeconds);
  }

  function compareReports(m, local) {
    if (!m?.winner || !m.pcWinner) return "";
    if (m.winner !== m.pcWinner) return uiText("Die Ergebnisse widersprechen sich. Prüfe beide Meldungen.");
    if (!Number.isSafeInteger(m.seconds) || !Number.isSafeInteger(m.pcSeconds)) return uiText("Eine Zeitangabe fehlt.");
    const delta = Math.abs(m.seconds - m.pcSeconds);
    // The two portal reports can agree while contradicting the local game.
    if (!delta) return local?.warning ? "" : uiText("Ergebnis und Spielzeit stimmen überein.");
    if (minorClockDifference(m)) return "";
    const diff = delta === 1 ? uiText("1 Sekunde") : delta + uiText(" Sekunden");
    return uiText("Gleiches Ergebnis. Die Spielzeiten weichen um ") + diff + uiText(" voneinander ab.") +
      (delta > 120 ? uiText(" Das liegt außerhalb der Portaltoleranz.") : "");
  }

  // The portal always scores the host's report. The guest's own file may
  // have arrived earlier, with a different winner or a different duration.
  function confirmationReport(m, player) {
    if (!player || !m?.id || !m.game || m.role !== "guest" || m.state !== "reported" ||
        m.opponent !== player || !m.host || m.host === player || !Number.isSafeInteger(m.seconds) ||
        m.seconds < 0 || m.seconds > 86400 || !["android","pc","draw"].includes(m.winner)) return "";
    const outcome = m.winner === "draw" ? uiText("Remis") :
      uiText("Sieger") + " · " + (m.winner === "android" ? m.host : m.opponent);
    return [m.game, outcome, m.seconds + " s"].join(" · ") + "\n" +
      uiText("Eine Bestätigung wertet die Meldung des Gastgebers.");
  }

  function retryNotice(report) {
    if (report?.state !== "pending" || !report.retryAt || !Number.isFinite(Date.parse(report.retryAt))) return "";
    return uiText("Nächster Sendeversuch frühestens am") + " " + formatTime(report.retryAt);
  }

  function reportStatus(report) {
    return [uiText(report.statusText), retryNotice(report)].filter(Boolean).join(" · ");
  }

  // A local score, a receipt for this player's report and confirmation
  // of the round are independent. Only the series API knows its rating.
  function roundDelivery(snapshot, match) {
    const self = snapshot.auth?.signedIn && snapshot.auth.player?.toLowerCase();
    const host = match?.host?.toLowerCase(), guest = match?.opponent?.toLowerCase();
    const hosting = match?.role === "host";
    if (!self || !host || !guest || host === guest || !match.id ||
        !(hosting ? self === host : match.role === "guest" && self === guest)) return "";
    const rows = (snapshot.reports || []).filter(row => row.matchId === match.id);
    if (rows.length > 1) return uiText("Meldungen in den Begegnungen prüfen.");
    const report = rows[0];
    if (report?.state === "accepted") {
      if (report.receipt === "host-disputed") return uiText("Host-Meldung gespeichert · Widerspruch des Gasts");
      return hosting ? uiText("Host-Meldung vom Portal angenommen") : uiText("Zusatzmeldung vom Portal angenommen");
    }
    if (report?.state === "rejected") return uiText("Meldung abgelehnt · Details prüfen");
    if (report?.state === "pending") {
      if (report.httpStatus === 409) return uiText("Meldekonflikt · Begegnung aktualisieren");
      if (report.httpStatus === 401) return uiText("Meldung gespeichert · Anmeldung prüfen");
      const retry = retryNotice(report);
      if (retry) return uiText("Meldung lokal gespeichert") + " · " + retry;
      return report.attempts > 0 ? uiText("Meldung gespeichert · Antwort noch offen") : uiText("Meldung lokal gespeichert");
    }
    if (match.mode === "roper") {
      return match.state === "paired" ? (hosting ? uiText("Du meldest das Ergebnis manuell.") : uiText("Der Gastgeber meldet das Ergebnis.")) : "";
    }
    if (match.mode !== "bng" || !["paired","reported"].includes(match.state)) return "";
    const observation = snapshot.observation;
    if (observation?.matchId === match.id) {
      if (observation.error) return uiText("Automatische Meldung fehlgeschlagen · Details prüfen");
      if (observation.active) return uiText("Spielergebnis wird geprüft …");
    }
    if (hosting ? match.winner : match.pcWinner) return "";
    return uiText("Keine automatische Meldung belegt · Details prüfen");
  }

  return { matchActions, hasNetworkRole, hostDeadline, hostReady, canOpenNetwork, rematchCandidates, openSeriesCard, hasHostExpiry, hostPresence, publicSeeking, formatTime, formatRenewed, modeText, serverText, smallClockDelta, minorClockDifference, compareReports, confirmationReport, roundDelivery, reportStatus };
});
