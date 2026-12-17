// Only the native bridge can contact the configured portal or write the ZIP.
window.PilotInfo = (() => {
  "use strict";
  const byId = id => document.getElementById(id);
  const t = source => window.BngLocale.text(source);

  const preference = "bng.desktop.autoPortal";
  function autoPortal() {
    try { return localStorage.getItem(preference) !== "0"; }
    catch { return false; }
  }
  function mount({show, bridgeCall}) {
    const automatic = byId("auto-portal");
    automatic.checked = autoPortal();
    automatic.addEventListener("change", () => {
      try {
        localStorage.setItem(preference, automatic.checked ? "1" : "0");
        if (autoPortal() !== automatic.checked) throw Error();
      } catch {
        automatic.checked = autoPortal();
        byId("portal-message").textContent = t("Die Einstellung konnte nicht gespeichert werden.");
      }
    });
    const badge = byId("portal-state"), retry = byId("portal-retry");
    async function checkPortal() {
      if (retry.disabled) return;
      retry.disabled = true;
      badge.hidden = false;
      badge.className = "badge badge--stale";
      badge.textContent = t("Prüfe Portal …");
      let state;
      try { state = (await bridgeCall("PortalStatus")).status; }
      catch { /* Never show a raw exception or a response body. */ }
      const ok = state === "online";
      badge.classList.toggle("badge--live", ok);
      badge.classList.toggle("badge--stale", !ok);
      badge.textContent = ok ? t("Portal online") : state === "offline" ? t("Portal offline") : t("Status unbekannt");
      byId("portal-message").textContent = ok ? "" : state === "offline"
        ? t("Das Portal ist nicht erreichbar. Prüfe deine Internetverbindung und versuche es erneut.")
        : t("Die Portalverbindung konnte nicht geprüft werden. Versuche es erneut.");
      byId("portal-notice").hidden = ok;
      retry.disabled = false;
    }
    retry.addEventListener("click", checkPortal);
    if (autoPortal()) checkPortal();
    else {
      badge.hidden = false;
      badge.className = "badge badge--stale";
      badge.textContent = t("Automatische Portalverbindung ist aus.");
      byId("portal-notice").hidden = false;
      byId("portal-message").textContent = t("Du kannst das Portal mit Erneut versuchen oder durch eine Anmeldung verbinden.");
    }

    const actions = byId("diagnostics-actions"), status = byId("diagnostics-status");
    const preview = byId("diagnostics-preview"), review = byId("diagnostics-review");
    const save = byId("diagnostics-save"), clear = byId("diagnostics-delete");
    byId("diagnostics-link").addEventListener("click", () => {
      show("settings");
      const heading = byId("diagnostics-title");
      heading.focus({preventScroll:true});
      heading.scrollIntoView({block:"start"});
    });

    function showPreview(content) {
      // Keep the exact package text, even if it looks like HTML or a UI phrase.
      preview.textContent = content;
      preview.hidden = !content;
      review.setAttribute("aria-expanded", String(!preview.hidden));
    }
    async function run(method) {
      if (actions.getAttribute("aria-busy") === "true") return;
      if (method === "SaveDiagnostics" && preview.hidden) return;
      if (method === "ClearDiagnostics" &&
        !window.confirm(t("Lokale Protokolle dieses Profils löschen? Gespeicherte ZIP-Dateien bleiben erhalten."))) return;
      actions.setAttribute("aria-busy", "true");
      review.disabled = save.disabled = clear.disabled = true;
      status.textContent = t("Bitte warten …");
      try {
        const args = method === "SaveDiagnostics" ? [t("Diagnosepaket speichern")] : [];
        const result = await bridgeCall(method, ...args);
        if (result.cancelled) {
          status.textContent = t("Speichern abgebrochen.");
          return;
        }
        if (result.error) throw new Error();
        if (method === "DiagnosticPreview" && typeof result.preview === "string" && result.preview) {
          showPreview(result.preview);
          status.textContent = t("Die Vorschau gilt zehn Minuten. Wähle eine neue ZIP-Datei außerhalb des Profilordners.");
          preview.scrollTop = 0;
          preview.focus();
        } else if (method === "SaveDiagnostics" && result.saved) {
          showPreview("");
          status.textContent = t("Das Diagnosepaket wurde auf diesem PC gespeichert.");
        } else if (method === "ClearDiagnostics" && result.cleared) {
          showPreview("");
          status.textContent = t("Die lokalen Protokolle wurden gelöscht.");
        } else {
          throw new Error();
        }
      } catch {
        showPreview("");
        status.textContent = method === "SaveDiagnostics"
          ? t("Speichern fehlgeschlagen. Öffne die Vorschau erneut und wähle einen neuen Dateinamen in einem beschreibbaren Ordner.")
          : method === "ClearDiagnostics" ? t("Die Protokolle konnten nicht vollständig gelöscht werden.")
          : t("Die Diagnosevorschau ist nicht verfügbar. Prüfe die Schreibrechte für dein Profil.");
      } finally {
        actions.setAttribute("aria-busy", "false");
        review.disabled = clear.disabled = false;
        save.disabled = preview.hidden;
      }
    }
    review.addEventListener("click", () => run("DiagnosticPreview"));
    save.addEventListener("click", () => run("SaveDiagnostics"));
    clear.addEventListener("click", () => run("ClearDiagnostics"));
  }
  return Object.freeze({mount, autoPortal});
})();
