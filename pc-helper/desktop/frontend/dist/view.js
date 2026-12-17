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
  function canOpenNetwork(match, player) {
    if (!player || !match?.id || match.state !== "paired" || match.hostState === "closed") return false;
    const host = match.role === "host";
    if ((!host && match.role !== "guest") || (host ? match.host : match.opponent) !== player) return false;
    if (match.appPaired && (host || match.mode !== "bng")) return false;
    const actions = matchActions(match);
    return match.mode === "bng" ? actions.includes("observe") :
      match.mode === "roper" && actions.includes(host ? "host-presence" : "cancel");
  }

  function hasHostExpiry(match) {
    return !!(match && typeof match.hostUntil === "string" && match.hostUntil.length > 0);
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

  function compareReports(m) {
    if (!m?.winner || !m.pcWinner) return "";
    if (m.winner !== m.pcWinner) return uiText("Die Ergebnisse widersprechen sich. Prüfe beide Meldungen.");
    if (!Number.isSafeInteger(m.seconds) || !Number.isSafeInteger(m.pcSeconds)) return uiText("Eine Zeitangabe fehlt.");
    const delta = Math.abs(m.seconds - m.pcSeconds);
    if (!delta) return uiText("Ergebnis und Spielzeit stimmen überein.");
    const diff = delta === 1 ? uiText("1 Sekunde") : delta + uiText(" Sekunden");
    return uiText("Gleiches Ergebnis. Die Spielzeiten weichen um ") + diff + uiText(" voneinander ab.") +
      (delta > 120 ? uiText(" Das liegt außerhalb der Portaltoleranz.") : "");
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

  return { matchActions, canOpenNetwork, rematchCandidates, hasHostExpiry, publicSeeking, formatTime, formatRenewed, modeText, serverText, compareReports, roundDelivery };
});
