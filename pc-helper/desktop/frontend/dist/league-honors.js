// The portal decides whether a nomination can be published. Only a new
// public shelf read can add an honour to the collection.
(() => {
  "use strict";
  const t = globalThis.BngLocale?.text || (s => s);
  const kinds = {writer:t("Chronist"),host:t("Turnierleitung"),pioneer:t("Wegbereiter")};
  const validReason = text => !!text.trim() && text.length<=600 && [...text].length<=300 &&
    !/[\x00-\x08\x0b-\x1f\x7f-\x9f\u202a-\u202e\u2066-\u2069\ud800-\udfff]/u.test(text);

  function render({cabinet,p,node,button,label,validRef,active,commit}) {
    const choices = p.honorChoices;
    if (!Array.isArray(choices) || !choices.length || choices.length>3) return;
    const refs = new Set(), seen = new Set();
    for (const item of [...p.shelf.items,...p.shelf.pins]) {
      if (item.family==="honor") seen.add(item.kind);
    }
    for (const choice of choices) {
      if (!choice || typeof choice.kind!=="string" || !Object.hasOwn(kinds,choice.kind) ||
          seen.has(choice.kind) || !validRef(choice.ref) || refs.has(choice.ref)) return;
      seen.add(choice.kind);
      refs.add(choice.ref);
    }
    const area = node("div","shelf-nomination");
    const start = button(t("Ehrung vorschlagen"),edit);
    area.append(start);
    cabinet.querySelector("summary").after(area);
    const live = element => cabinet.open && active() && area.contains(element);
    function edit() {
      if (!live(start)) return;
      const form = node("div","league-guest-editor honor-editor");
      const title = node("h4","subhead",t("Ehrung für %s",p.name));
      const awards = node("div","actions honor-kinds");
      awards.setAttribute("role","group");
      awards.setAttribute("aria-label",t("Ehrung vorschlagen"));
      let selected = choices[0], approved;
      for (const choice of choices) {
        const b = button(kinds[choice.kind],() => {
          if (!live(b) || choice===selected) return;
          selected = choice;
          reset();
        });
        awards.append(b);
      }
      const reason = node("textarea");
      reason.rows = 3;
      reason.autocomplete = "off";
      reason.spellcheck = false;
      reason.setAttribute("aria-label",t("Begründung"));
      const count = node("span","meta");
      const field = label(t("Begründung"),reason);
      field.firstChild.append(count);
      const hint = node("p","note",t("Prüfe die Ehrung und die Begründung."));
      const review = node("p","meta",t("Eine unabhängige Person prüft den Vorschlag. Bei Zustimmung wird deine Begründung öffentlich. Nenne keine privaten Daten."));
      const confirm = node("input");
      confirm.type = "checkbox";
      confirm.setAttribute("aria-label",t("Vorschlag bestätigen"));
      const text = node("span");
      const consent = node("label","league-guest-consent",confirm,text);
      const cancel = button(t("Abbrechen"),()=>{ if (live(cancel)) close(true); });
      const send = button(t("Vorschlag einreichen"),submit,"");
      form.append(title,awards,field,hint,review,consent,node("div","actions",cancel,send));
      area.replaceChildren(form);
      function close(focus) {
        cabinet.removeEventListener("toggle",onToggle);
        cabinet.removeEventListener("dismiss",dismiss);
        reason.value = "";
        approved = null;
        confirm.checked = false;
        send.disabled = true;
        area.replaceChildren(start);
        if (focus) start.focus();
      }
      function onToggle() { if (!cabinet.open) close(false); }
      function dismiss() { close(false); }
      function permitted() {
        return live(send) && confirm.checked && approved?.choice===selected &&
          approved.value===reason.value && validReason(reason.value);
      }
      function reset() {
        approved = null;
        confirm.checked = false;
        send.disabled = true;
        const value = reason.value;
        count.textContent = (value.length>600 ? "300+" : [...value].length)+" / 300";
        confirm.disabled = !validReason(value);
        hint.hidden = !value || !confirm.disabled;
        reason.setAttribute("aria-invalid",String(!hint.hidden));
        for (const [i,b] of [...awards.children].entries()) {
          b.setAttribute("aria-pressed",String(choices[i]===selected));
          b.classList.toggle("btn--secondary",choices[i]!==selected);
        }
        text.textContent = t("Ich schlage %s für die Ehrung „%s“ vor.",p.name,kinds[selected.kind]);
      }
      function submit() {
        if (!permitted()) return;
        const value = approved.value.trim();
        close(false);
        // Remove all controls before dispatch. An ambiguous receipt must
        // never re-enable the previous draft or its confirmation.
        const waiting = node("p","meta",t("Vorschlag wird gesendet …"));
        area.replaceChildren(waiting);
        commit(selected.ref,value,waiting);
      }
      confirm.addEventListener("change",()=>{
        approved = confirm.checked ? {choice:selected,value:reason.value} : null;
        send.disabled = !permitted();
      });
      reason.addEventListener("input",reset);
      form.addEventListener("keydown",e=>{
        if (e.key==="Escape" && !e.isComposing && live(form)) { e.preventDefault(); close(true); }
      });
      cabinet.addEventListener("toggle",onToggle);
      cabinet.addEventListener("dismiss",dismiss);
      reset();
      awards.firstChild.focus();
    }
  }
  window.BngLeagueHonors=Object.freeze({render});
})();
